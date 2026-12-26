#include "core/DesktopUpdater.hpp"
#include "core/AppConfigStore.hpp"

#include <QCryptographicHash>
#include <QDir>
#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>
#include <QProcess>
#include <QRegularExpression>
#include <QUrl>

DesktopUpdater::DesktopUpdater(AppConfigStore* config, QObject* parent)
    : QObject(parent), m_config(config) {
    m_nam.setTransferTimeout(60000);
}

DesktopUpdater::~DesktopUpdater() {
    auto abortReply = [this](QPointer<QNetworkReply>& r) {
        if (r) {
            QNetworkReply* ptr = r.data();
            r.clear();
            QObject::disconnect(ptr, nullptr, this, nullptr);
            if (ptr->isRunning()) {
                ptr->abort();
            }
            ptr->deleteLater();
        }
    };
    abortReply(m_checkReply);
    abortReply(m_activeReply);
    if (m_saveFile) {
        m_saveFile->cancelWriting();
        m_saveFile.reset();
    }
}

int DesktopUpdater::compareVersions(const QString& a, const QString& b) {
    auto parseParts = [](const QString& raw) -> QList<int> {
        QString s = raw.trimmed();
        if (s.startsWith('v', Qt::CaseInsensitive)) s = s.mid(1);
        const int dash = s.indexOf('-');
        if (dash > 0) s = s.left(dash);
        QList<int> nums;
        for (const QString& p : s.split('.', Qt::SkipEmptyParts)) {
            nums.append(p.toInt());
        }
        return nums;
    };
    const QList<int> va = parseParts(a);
    const QList<int> vb = parseParts(b);
    const int n = qMax(va.size(), vb.size());
    for (int i = 0; i < n; ++i) {
        const int xa = (i < va.size()) ? va.at(i) : 0;
        const int xb = (i < vb.size()) ? vb.at(i) : 0;
        if (xa != xb) return (xa < xb) ? -1 : 1;
    }
    return 0;
}

void DesktopUpdater::applyFromAppInfo(const QVariantMap& info) {
    m_latestVersion = info.value(QStringLiteral("desktop_version")).toString().trimmed();
    QString msiUrl = info.value(QStringLiteral("desktop_msi_url")).toString().trimmed();
    QString exeUrl = info.value(QStringLiteral("desktop_download_url")).toString().trimmed();
    QString base = m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in");
    while (base.endsWith('/')) base.chop(1);
    auto resolveRel = [&base](const QString& u) {
        if (u.startsWith('/')) return base + u;
        return u;
    };
    msiUrl = resolveRel(msiUrl);
    exeUrl = resolveRel(exeUrl);
    if (!msiUrl.isEmpty()) {
        m_downloadUrl = msiUrl;
        m_expectedSize = static_cast<qint64>(info.value(QStringLiteral("desktop_msi_size")).toDouble());
        m_expectedSha256 = info.value(QStringLiteral("desktop_msi_sha256")).toString().trimmed().toLower();
    } else {
        m_downloadUrl = exeUrl;
        m_expectedSize = static_cast<qint64>(info.value(QStringLiteral("desktop_size")).toDouble());
        m_expectedSha256 = info.value(QStringLiteral("desktop_sha256")).toString().trimmed().toLower();
    }
    m_releaseNotes = info.value(QStringLiteral("desktop_release_notes")).toString().trimmed();

    m_updateAvailable = !m_latestVersion.isEmpty() && !m_downloadUrl.isEmpty() &&
                        compareVersions(currentVersion(), m_latestVersion) < 0;
    if (m_updateAvailable) {
        m_statusMessage = QStringLiteral("AuroraPlay Desktop v%1 is available!").arg(m_latestVersion);
    } else if (!m_latestVersion.isEmpty()) {
        m_statusMessage = QStringLiteral("You are running the latest version (v%1).").arg(currentVersion());
    } else {
        m_statusMessage = QStringLiteral("Connected; no desktop installer release published on server yet.");
    }
    emit statusChanged();
}

void DesktopUpdater::checkForUpdates() {
    if (m_checking) return;
    const QString base = m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in");
    m_checking = true;
    m_statusMessage = QStringLiteral("Checking %1 for desktop releases...").arg(QUrl(base).host());
    emit statusChanged();

    QNetworkRequest req{QUrl(base + QStringLiteral("/api/app/info"))};
    req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(currentVersion()));
    QNetworkReply* reply = m_nam.get(req);
    m_checkReply = reply;
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        m_checking = false;
        const QByteArray raw = (reply->isOpen() && reply->isReadable()) ? reply->readAll() : QByteArray();
        const QJsonDocument doc = QJsonDocument::fromJson(raw);
        if (reply->error() == QNetworkReply::NoError && doc.isObject()) {
            applyFromAppInfo(doc.object().toVariantMap());
        } else {
            const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const QString msg = status >= 400
                ? QStringLiteral("HTTP %1 from %2").arg(status).arg(reply->url().path())
                : reply->errorString();
            qWarning("[Updater] Update check failed (%s): %s", qPrintable(reply->url().toString()), qPrintable(msg));
            m_statusMessage = QStringLiteral("Update check failed: %1").arg(msg);
            emit statusChanged();
        }
        reply->deleteLater();
    });
}

QString DesktopUpdater::detectInstallerKind(const QByteArray& bytes) {
    // Windows Installer MSI is an OLE Compound File (D0 CF 11 E0 A1 B1 1A E1)
    if (bytes.size() >= 8 &&
        static_cast<unsigned char>(bytes.at(0)) == 0xD0 &&
        static_cast<unsigned char>(bytes.at(1)) == 0xCF &&
        static_cast<unsigned char>(bytes.at(2)) == 0x11 &&
        static_cast<unsigned char>(bytes.at(3)) == 0xE0) {
        return QStringLiteral("msi");
    }
    if (bytes.size() >= 2 && bytes.at(0) == 'M' && bytes.at(1) == 'Z') {
        return QStringLiteral("exe");
    }
    return QString();
}

void DesktopUpdater::downloadAndInstall() {
    if (m_downloading || m_downloadUrl.isEmpty()) return;

    m_downloadExpectedSha256 = m_expectedSha256.trimmed().toLower();
    m_downloadVersion = m_latestVersion;
    if (m_downloadExpectedSha256.isEmpty()) {
        m_statusMessage = QStringLiteral("Update rejected: missing SHA-256 verification digest.");
        emit statusChanged();
        return;
    }

    m_downloading = true;
    m_downloadProgress = 0.0;
    m_statusMessage = QStringLiteral("Downloading AuroraPlay v%1 setup...").arg(m_downloadVersion);
    emit statusChanged();

    const bool expectsMsi = m_downloadUrl.contains(QStringLiteral(".msi"), Qt::CaseInsensitive);
    const QString updDir = (m_config ? m_config->configDir() : QDir::tempPath()) + QStringLiteral("/updates");
    QDir().mkpath(updDir);
    const QString ext = expectsMsi ? QStringLiteral("msi") : QStringLiteral("exe");
    const QString versionTag = m_downloadVersion.isEmpty() ? QStringLiteral("latest") : m_downloadVersion;
    const QString baseSetupPath = QDir(updDir).filePath(QStringLiteral("AuroraPlay-Setup-v%1.%2").arg(versionTag, ext));
    QFile::remove(baseSetupPath);

    if (m_saveFile) {
        m_saveFile->cancelWriting();
        m_saveFile.reset();
    }
    auto saveFile = std::make_unique<QSaveFile>(baseSetupPath);
    if (!saveFile->open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        m_downloading = false;
        m_statusMessage = QStringLiteral("Cannot open installer path for writing.");
        emit statusChanged();
        return;
    }
    m_saveFile = std::move(saveFile);

    QNetworkRequest req{QUrl(m_downloadUrl)};
    req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
    req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(currentVersion()));
    QNetworkReply* reply = m_nam.get(req);
    m_activeReply = reply;

    auto hasher = std::make_shared<QCryptographicHash>(QCryptographicHash::Sha256);
    auto headerBytes = std::make_shared<QByteArray>();
    auto writeFailed = std::make_shared<bool>(false);

    auto ingestChunk = [this, hasher, headerBytes, writeFailed](const QByteArray& chunk) {
        if (chunk.isEmpty() || *writeFailed || !m_saveFile) return;
        if (headerBytes->size() < 8) {
            headerBytes->append(chunk.left(8 - headerBytes->size()));
        }
        hasher->addData(chunk);
        const qint64 written = m_saveFile->write(chunk);
        if (written != chunk.size()) {
            *writeFailed = true;
        }
    };

    connect(reply, &QNetworkReply::readyRead, this, [reply, ingestChunk]() {
        if (reply->isOpen() && reply->isReadable()) {
            ingestChunk(reply->readAll());
        }
    });

    connect(reply, &QNetworkReply::downloadProgress, this, [this](qint64 rx, qint64 tot) {
        const qint64 denom = (tot > 0) ? tot : m_expectedSize;
        if (denom > 0) {
            m_downloadProgress = qBound(0.0, static_cast<double>(rx) / static_cast<double>(denom), 1.0);
            emit statusChanged();
        }
    });

    connect(reply, &QNetworkReply::finished, this, [this, reply, updDir, versionTag, baseSetupPath, ext, hasher, headerBytes, writeFailed, ingestChunk]() {
        m_downloading = false;
        if (m_activeReply == reply) {
            m_activeReply.clear();
        }
        if (reply->isOpen() && reply->isReadable()) {
            ingestChunk(reply->readAll());
        }

        const QNetworkReply::NetworkError netErr = reply->error();
        const QString errStr = reply->errorString();
        reply->deleteLater();

        if (netErr != QNetworkReply::NoError || *writeFailed) {
            if (m_saveFile) {
                m_saveFile->cancelWriting();
                m_saveFile.reset();
            }
            m_statusMessage = *writeFailed
                ? QStringLiteral("Failed writing installer to disk.")
                : QStringLiteral("Update download failed: %1").arg(errStr);
            emit statusChanged();
            return;
        }

        const QString kind = detectInstallerKind(*headerBytes);
        if (kind.isEmpty()) {
            if (m_saveFile) {
                m_saveFile->cancelWriting();
                m_saveFile.reset();
            }
            m_statusMessage = QStringLiteral("Downloaded installer is not a valid Windows MSI or executable.");
            emit statusChanged();
            return;
        }

        const QString actualSha = QString::fromLatin1(hasher->result().toHex()).toLower();
        if (m_downloadExpectedSha256.isEmpty() || actualSha != m_downloadExpectedSha256) {
            if (m_saveFile) {
                m_saveFile->cancelWriting();
                m_saveFile.reset();
            }
            m_statusMessage = QStringLiteral("Installer SHA-256 verification failed!");
            emit statusChanged();
            return;
        }

        const bool committed = m_saveFile && m_saveFile->commit();
        m_saveFile.reset();
        if (!committed) {
            m_statusMessage = QStringLiteral("Cannot finalize installer on disk.");
            emit statusChanged();
            return;
        }

        QString setupPath = baseSetupPath;
        if (kind != ext) {
            setupPath = QDir(updDir).filePath(QStringLiteral("AuroraPlay-Setup-v%1.%2").arg(versionTag, kind));
            QFile::remove(setupPath);
            if (!QFile::rename(baseSetupPath, setupPath)) {
                setupPath = baseSetupPath;
            }
        }

        m_downloadProgress = 1.0;
        m_statusMessage = QStringLiteral("Launching AuroraPlay v%1 installer...").arg(m_downloadVersion);
        emit statusChanged();

        bool started = false;
        const QString nativePath = QDir::toNativeSeparators(setupPath);
#ifdef Q_OS_WIN
        if (kind == QStringLiteral("msi")) {
            started = QProcess::startDetached(
                QStringLiteral("cmd.exe"),
                {QStringLiteral("/c"), QStringLiteral("ping"), QStringLiteral("-n"), QStringLiteral("3"),
                 QStringLiteral("127.0.0.1"), QStringLiteral(">nul"), QStringLiteral("&&"),
                 QStringLiteral("msiexec.exe"), QStringLiteral("/i"), nativePath,
                 QStringLiteral("/passive"), QStringLiteral("/norestart")});
        } else {
            started = QProcess::startDetached(
                QStringLiteral("cmd.exe"),
                {QStringLiteral("/c"), QStringLiteral("ping"), QStringLiteral("-n"), QStringLiteral("3"),
                 QStringLiteral("127.0.0.1"), QStringLiteral(">nul"), QStringLiteral("&&"),
                 nativePath, QStringLiteral("/SILENT")});
        }
#else
        if (kind == QStringLiteral("msi")) {
            started = QProcess::startDetached(
                QStringLiteral("msiexec.exe"),
                {QStringLiteral("/i"), nativePath, QStringLiteral("/passive"), QStringLiteral("/norestart")});
        } else {
            started = QProcess::startDetached(setupPath, {QStringLiteral("/SILENT")});
        }
#endif
        if (started) {
            emit readyToRestartForUpdate();
        } else {
            m_statusMessage = QStringLiteral("Failed to launch installer at %1").arg(setupPath);
            emit statusChanged();
        }
    });
}
