#include "core/DownloadManager.hpp"
#include "core/AppConfigStore.hpp"
#include "core/LocalFailoverProxy.hpp"

#include <QDateTime>
#include <QDesktopServices>
#include <QDir>
#include <QElapsedTimer>
#include <QFile>
#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QMetaObject>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QNetworkRequest>
#include <QPointer>
#include <QProcess>
#include <QRegularExpression>
#include <QSaveFile>
#include <QUrl>
#include <QUuid>

class DownloadWorker : public QObject {
    Q_OBJECT
public:
    explicit DownloadWorker(QObject* parent = nullptr) : QObject(parent) {}

public slots:
    void writeStateFile(const QString& statePath, const QByteArray& jsonBytes) {
        if (statePath.isEmpty()) return;
        QDir().mkpath(QFileInfo(statePath).absolutePath());
        QSaveFile f(statePath);
        if (f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
            f.write(jsonBytes);
            f.commit();
        }
    }

    void startTask(const QVariantMap& spec) {
        ensureNam();
        const QString id = spec.value(QStringLiteral("id")).toString();
        if (id.isEmpty()) return;

        cleanupSession(id, false);

        auto sess = std::make_shared<Session>();
        sess->id = id;
        sess->downloadUrl = spec.value(QStringLiteral("download_url")).toString();
        sess->mirrors = spec.value(QStringLiteral("mirrors")).toStringList();
        sess->localPath = spec.value(QStringLiteral("local_path")).toString();
        sess->partPath = sess->localPath + QStringLiteral(".part");
        sess->totalBytes = static_cast<qint64>(spec.value(QStringLiteral("total_bytes")).toDouble());
        sess->downloadedBytes = static_cast<qint64>(spec.value(QStringLiteral("downloaded_bytes")).toDouble());
        sess->supportsRange = spec.value(QStringLiteral("supports_range")).toBool();
        for (const QVariant& sv : spec.value(QStringLiteral("segments")).toList()) {
            const QVariantMap sm = sv.toMap();
            DownloadManager::ByteSegment seg;
            seg.start = static_cast<qint64>(sm.value(QStringLiteral("start")).toDouble());
            seg.end = static_cast<qint64>(sm.value(QStringLiteral("end")).toDouble());
            seg.downloaded = static_cast<qint64>(sm.value(QStringLiteral("downloaded")).toDouble());
            sess->segments.append(seg);
        }
        sess->progressClock.start();
        m_sessions.insert(id, sess);

        if (!sess->segments.isEmpty() && sess->totalBytes > 0) {
            if (!openPersistentPartFile(sess)) {
                m_sessions.remove(id);
                emit taskFailed(id, QStringLiteral("Cannot open output file for writing"));
                return;
            }
            for (int s = 0; s < sess->segments.size(); ++s) {
                const auto& seg = sess->segments.at(s);
                if (seg.start + seg.downloaded <= seg.end) {
                    launchSegment(sess, s, s, 0);
                }
            }
            return;
        }
        probeAndStart(sess);
    }

    void pauseTask(const QString& id) {
        cleanupSession(id, false);
    }

    void cancelTask(const QString& id, const QString& localPath) {
        cleanupSession(id, true, localPath);
    }

    void shutdownAll() {
        const QStringList ids = m_sessions.keys();
        for (const QString& id : ids) {
            cleanupSession(id, false);
        }
    }

signals:
    void taskMetadataReady(const QString& id, qint64 totalBytes, bool supportsRange, const QVariantList& segments);
    void taskProgress(const QString& id, qint64 totalDownloaded, const QVariantList& segProgress);
    void taskCompleted(const QString& id, qint64 totalBytes);
    void taskFailed(const QString& id, const QString& error);

private:
    struct Session {
        QString id;
        QString downloadUrl;
        QStringList mirrors;
        QString localPath;
        QString partPath;
        bool supportsRange = false;
        qint64 totalBytes = 0;
        qint64 downloadedBytes = 0;
        bool aborted = false;
        QList<DownloadManager::ByteSegment> segments;
        QList<QPointer<QNetworkReply>> replies;
        std::unique_ptr<QFile> partFile;
        QElapsedTimer progressClock;
    };

    void ensureNam() {
        if (!m_nam) {
            m_nam = new QNetworkAccessManager(this);
            m_nam->setTransferTimeout(30000);
        }
    }

    static QString resolveMirrorUrl(const Session& s, int mirrorIdx) {
        if (s.mirrors.isEmpty()) return s.downloadUrl;
        const int n = s.mirrors.size();
        return LocalFailoverProxy::rewriteUrlToMirror(s.downloadUrl, s.mirrors.at(((mirrorIdx % n) + n) % n));
    }

    static QVariantList serializeSegments(const QList<DownloadManager::ByteSegment>& segs) {
        QVariantList out;
        out.reserve(segs.size());
        for (const auto& seg : segs) {
            QVariantMap m;
            m.insert(QStringLiteral("start"), seg.start);
            m.insert(QStringLiteral("end"), seg.end);
            m.insert(QStringLiteral("downloaded"), seg.downloaded);
            out.append(m);
        }
        return out;
    }

    bool openPersistentPartFile(const std::shared_ptr<Session>& sess) {
        if (sess->partFile && sess->partFile->isOpen()) return true;
        QDir().mkpath(QFileInfo(sess->partPath).absolutePath());
        auto f = std::make_unique<QFile>(sess->partPath);
        if (!f->open(QIODevice::ReadWrite)) {
            return false;
        }
        sess->partFile = std::move(f);
        return true;
    }

    void cleanupSession(const QString& id, bool deleteFiles, const QString& fallbackLocalPath = QString()) {
        auto it = m_sessions.find(id);
        QString partPath;
        QString localPath = fallbackLocalPath;
        if (it != m_sessions.end()) {
            auto sess = it.value();
            sess->aborted = true;
            partPath = sess->partPath;
            if (localPath.isEmpty()) localPath = sess->localPath;
            for (const auto& r : sess->replies) {
                if (r) r->abort();
            }
            sess->replies.clear();
            if (sess->partFile) {
                if (sess->partFile->isOpen()) {
                    sess->partFile->flush();
                    sess->partFile->close();
                }
                sess->partFile.reset();
            }
            m_sessions.erase(it);
        }
        if (deleteFiles) {
            if (partPath.isEmpty() && !localPath.isEmpty()) {
                partPath = localPath + QStringLiteral(".part");
            }
            if (!partPath.isEmpty()) QFile::remove(partPath);
            if (!localPath.isEmpty()) QFile::remove(localPath);
        }
    }

    void probeAndStart(const std::shared_ptr<Session>& sess) {
        QNetworkRequest req{QUrl(sess->downloadUrl)};
        req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
        req.setRawHeader("Range", "bytes=0-0");
        req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));

        QNetworkReply* reply = m_nam->get(req);
        sess->replies.append(reply);
        connect(reply, &QNetworkReply::finished, this, [this, sess, reply]() {
            sess->replies.removeOne(reply);
            if (sess->aborted) {
                reply->deleteLater();
                return;
            }
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            qint64 total = -1;
            bool supportsRange = false;
            if (code == 206 && reply->hasRawHeader("Content-Range")) {
                const QString cr = QString::fromUtf8(reply->rawHeader("Content-Range"));
                const int slash = cr.lastIndexOf('/');
                if (slash > 0) {
                    bool ok = false;
                    const qint64 parsed = cr.mid(slash + 1).trimmed().toLongLong(&ok);
                    if (ok && parsed > 0) {
                        total = parsed;
                        supportsRange = true;
                    }
                }
            } else if (code == 200) {
                total = reply->header(QNetworkRequest::ContentLengthHeader).toLongLong();
            }
            if (reply->error() != QNetworkReply::NoError && code != 206 && code != 200) {
                const QString err = reply->errorString();
                reply->deleteLater();
                const QString id = sess->id;
                cleanupSession(id, false);
                emit taskFailed(id, err);
                return;
            }
            reply->deleteLater();

            sess->totalBytes = qMax<qint64>(0, total);
            sess->supportsRange = supportsRange;
            sess->downloadedBytes = 0;

            QFile::remove(sess->partPath);
            if (!openPersistentPartFile(sess)) {
                const QString id = sess->id;
                cleanupSession(id, false);
                emit taskFailed(id, QStringLiteral("Cannot open output file for writing"));
                return;
            }

            const int conns = (sess->supportsRange && sess->totalBytes >= 4 * 1024 * 1024) ? 4 : 1;
            sess->segments = DownloadManager::planSegments(sess->totalBytes > 0 ? sess->totalBytes : 1, conns);
            if (sess->totalBytes == 0) {
                sess->segments = {{0, -1, 0}};
            }

            emit taskMetadataReady(sess->id, sess->totalBytes, sess->supportsRange, serializeSegments(sess->segments));

            for (int s = 0; s < sess->segments.size(); ++s) {
                launchSegment(sess, s, s, 0);
            }
        });
    }

    void launchSegment(const std::shared_ptr<Session>& sess, int segIdx, int mirrorOffset, int retryCount) {
        if (sess->aborted || segIdx < 0 || segIdx >= sess->segments.size()) return;
        const auto& seg = sess->segments.at(segIdx);
        const qint64 reqStart = seg.start + seg.downloaded;
        if (seg.end >= 0 && reqStart > seg.end) return;

        const QString url = resolveMirrorUrl(*sess, mirrorOffset);
        QNetworkRequest req{QUrl(url)};
        req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
        req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));
        if (sess->supportsRange && seg.end >= 0) {
            req.setRawHeader("Range", QStringLiteral("bytes=%1-%2").arg(reqStart).arg(seg.end).toUtf8());
        }

        QNetworkReply* reply = m_nam->get(req);
        reply->setReadBufferSize(512 * 1024);
        sess->replies.append(reply);

        connect(reply, &QNetworkReply::readyRead, this, [this, sess, reply, segIdx]() {
            if (sess->aborted || segIdx >= sess->segments.size() || !sess->partFile || !sess->partFile->isOpen()) return;
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code >= 400) return;

            const QByteArray chunk = reply->readAll();
            if (chunk.isEmpty()) return;

            auto& segRef = sess->segments[segIdx];
            const qint64 writePos = segRef.start + segRef.downloaded;
            if (!sess->partFile->seek(writePos)) return;
            const qint64 written = sess->partFile->write(chunk);
            if (written > 0) {
                segRef.downloaded += written;
                sess->downloadedBytes += written;
                if (sess->progressClock.elapsed() >= 250) {
                    sess->progressClock.restart();
                    emit taskProgress(sess->id, sess->downloadedBytes, serializeSegments(sess->segments));
                }
            }
        });

        connect(reply, &QNetworkReply::finished, this, [this, sess, reply, segIdx, mirrorOffset, retryCount]() {
            sess->replies.removeOne(reply);
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const QNetworkReply::NetworkError netErr = reply->error();
            const QString errStr = reply->errorString();
            reply->deleteLater();

            if (sess->aborted || segIdx >= sess->segments.size()) return;

            const auto& segRef = sess->segments.at(segIdx);
            const bool segDone = (segRef.end < 0 && netErr == QNetworkReply::NoError && code < 400) ||
                                 (segRef.end >= 0 && (segRef.start + segRef.downloaded > segRef.end));
            if (!segDone) {
                if (retryCount < 6 && netErr != QNetworkReply::OperationCanceledError) {
                    QTimer::singleShot(800, this, [this, sess, segIdx, mirrorOffset, retryCount]() {
                        launchSegment(sess, segIdx, mirrorOffset + 1, retryCount + 1);
                    });
                    return;
                }
                const QString id = sess->id;
                const QString err = errStr.isEmpty() ? QStringLiteral("Segment download interrupted (HTTP %1)").arg(code) : errStr;
                cleanupSession(id, false);
                emit taskFailed(id, err);
                return;
            }

            bool allComplete = true;
            for (const auto& s : sess->segments) {
                if (s.end >= 0 && s.start + s.downloaded <= s.end) {
                    allComplete = false;
                    break;
                }
            }
            if (allComplete) {
                const QString id = sess->id;
                const QString partPath = sess->partPath;
                const QString localPath = sess->localPath;
                qint64 finalBytes = sess->totalBytes;
                cleanupSession(id, false);
                QFile::remove(localPath);
                QFile::rename(partPath, localPath);
                if (finalBytes <= 0) {
                    finalBytes = QFileInfo(localPath).size();
                }
                emit taskCompleted(id, finalBytes);
            }
        });
    }

    QNetworkAccessManager* m_nam = nullptr;
    QHash<QString, std::shared_ptr<Session>> m_sessions;
};

DownloadManager::DownloadManager(AppConfigStore* config, LocalFailoverProxy* proxy, QObject* parent)
    : QObject(parent), m_config(config), m_proxy(proxy) {
    loadState();

    m_worker = new DownloadWorker();
    m_worker->moveToThread(&m_workerThread);
    connect(&m_workerThread, &QThread::finished, m_worker, &QObject::deleteLater);

    connect(m_worker, &DownloadWorker::taskMetadataReady, this, [this](const QString& id, qint64 totalBytes, bool supportsRange, const QVariantList& segments) {
        const int idx = indexById(id);
        if (idx < 0) return;
        auto& t = m_tasks[idx];
        t.totalBytes = totalBytes;
        t.supportsRange = supportsRange;
        t.downloadedBytes = 0;
        t.segments.clear();
        for (const QVariant& sv : segments) {
            const QVariantMap sm = sv.toMap();
            t.segments.append({
                static_cast<qint64>(sm.value(QStringLiteral("start")).toDouble()),
                static_cast<qint64>(sm.value(QStringLiteral("end")).toDouble()),
                static_cast<qint64>(sm.value(QStringLiteral("downloaded")).toDouble()),
            });
        }
        scheduleSaveState();
        emit itemsChanged();
    }, Qt::QueuedConnection);

    connect(m_worker, &DownloadWorker::taskProgress, this, [this](const QString& id, qint64 totalDownloaded, const QVariantList& segProgress) {
        const int idx = indexById(id);
        if (idx < 0) return;
        auto& t = m_tasks[idx];
        t.downloadedBytes = totalDownloaded;
        for (int i = 0; i < segProgress.size() && i < t.segments.size(); ++i) {
            const QVariantMap sm = segProgress.at(i).toMap();
            t.segments[i].downloaded = static_cast<qint64>(sm.value(QStringLiteral("downloaded")).toDouble());
        }
    }, Qt::QueuedConnection);

    connect(m_worker, &DownloadWorker::taskCompleted, this, [this](const QString& id, qint64 finalBytes) {
        const int idx = indexById(id);
        if (idx < 0) return;
        auto& t = m_tasks[idx];
        t.totalBytes = finalBytes;
        t.downloadedBytes = finalBytes;
        t.status = QStringLiteral("completed");
        t.speedBps = 0.0;
        m_speedTrackers.remove(id);
        scheduleSaveState(true);
        emit itemsChanged();
        emit downloadCompleted(t.id, t.localPath);
    }, Qt::QueuedConnection);

    connect(m_worker, &DownloadWorker::taskFailed, this, [this](const QString& id, const QString& err) {
        const int idx = indexById(id);
        if (idx < 0) return;
        m_tasks[idx].status = QStringLiteral("failed");
        m_tasks[idx].error = err;
        m_tasks[idx].speedBps = 0.0;
        m_speedTrackers.remove(id);
        scheduleSaveState(true);
        emit itemsChanged();
    }, Qt::QueuedConnection);

    m_workerThread.start();

    m_saveDebounceTimer.setSingleShot(true);
    m_saveDebounceTimer.setInterval(2500);
    connect(&m_saveDebounceTimer, &QTimer::timeout, this, [this]() {
        if (!m_config || !m_workerThread.isRunning() || !m_worker) return;
        const QString path = m_config->downloadsStatePath();
        const QByteArray payload = serializeStateJson();
        m_lastPersistMs = QDateTime::currentMSecsSinceEpoch();
        QMetaObject::invokeMethod(m_worker, "writeStateFile", Qt::QueuedConnection,
                                  Q_ARG(QString, path), Q_ARG(QByteArray, payload));
    });

    m_tickTimer.setInterval(750);
    connect(&m_tickTimer, &QTimer::timeout, this, [this]() {
        bool anyActive = false;
        const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
        for (int i = 0; i < m_tasks.size(); ++i) {
            auto& t = m_tasks[i];
            if (t.status != QStringLiteral("downloading")) continue;
            anyActive = true;
            auto& w = m_speedTrackers[t.id];
            if (w.lastTickMs > 0 && nowMs > w.lastTickMs) {
                const qint64 deltaB = qMax<qint64>(0, t.downloadedBytes - w.lastTickBytes);
                const double inst = (static_cast<double>(deltaB) * 1000.0) / static_cast<double>(nowMs - w.lastTickMs);
                t.speedBps = t.speedBps > 0.0 ? (t.speedBps * 0.5 + inst * 0.5) : inst;
            }
            w.lastTickBytes = t.downloadedBytes;
            w.lastTickMs = nowMs;
        }
        if (anyActive) {
            if (nowMs - m_lastPersistMs >= 5000) {
                scheduleSaveState();
            }
            emit itemsChanged();
        }
    });
    m_tickTimer.start();
}

DownloadManager::~DownloadManager() {
    m_tickTimer.stop();
    m_saveDebounceTimer.stop();
    if (m_worker && m_workerThread.isRunning()) {
        QMetaObject::invokeMethod(m_worker, "shutdownAll", Qt::BlockingQueuedConnection);
        m_workerThread.quit();
        m_workerThread.wait(3000);
    }
    writeStateSync();
}

QString DownloadManager::sanitizeFileName(const QString& raw) {
    QString s = raw.trimmed();
    static const QRegularExpression bad(QStringLiteral(R"([\\/:*?"<>|]+)"));
    s.replace(bad, QStringLiteral("_"));
    if (s.isEmpty()) return QStringLiteral("AuroraPlay-Media.mkv");
    return s;
}

QList<DownloadManager::ByteSegment> DownloadManager::planSegments(qint64 totalSize, int connections) {
    QList<ByteSegment> out;
    if (totalSize <= 0) return out;
    const int n = qBound(1, connections, 8);
    if (n == 1 || totalSize < 4 * 1024 * 1024) {
        out.append({0, totalSize - 1, 0});
        return out;
    }
    const qint64 chunkSize = totalSize / n;
    qint64 cur = 0;
    for (int i = 0; i < n; ++i) {
        const qint64 end = (i == n - 1) ? (totalSize - 1) : (cur + chunkSize - 1);
        out.append({cur, end, 0});
        cur = end + 1;
    }
    return out;
}

QVariantList DownloadManager::items() const {
    QVariantList list;
    list.reserve(m_tasks.size());
    for (const auto& t : m_tasks) {
        QVariantMap m;
        m.insert(QStringLiteral("id"), t.id);
        m.insert(QStringLiteral("title_id"), t.titleId);
        m.insert(QStringLiteral("msg_id"), t.msgId);
        m.insert(QStringLiteral("title"), t.title);
        m.insert(QStringLiteral("file_name"), t.fileName);
        m.insert(QStringLiteral("quality_label"), t.qualityLabel);
        m.insert(QStringLiteral("poster_url"), t.posterUrl);
        m.insert(QStringLiteral("local_path"), t.localPath);
        m.insert(QStringLiteral("status"), t.status);
        m.insert(QStringLiteral("error"), t.error);
        m.insert(QStringLiteral("total_bytes"), t.totalBytes);
        m.insert(QStringLiteral("downloaded_bytes"), t.downloadedBytes);
        m.insert(QStringLiteral("speed_bps"), t.speedBps);
        const double prog = (t.totalBytes > 0) ? qBound(0.0, static_cast<double>(t.downloadedBytes) / static_cast<double>(t.totalBytes), 1.0) : 0.0;
        m.insert(QStringLiteral("progress"), prog);
        list.append(m);
    }
    return list;
}

int DownloadManager::activeCount() const {
    int c = 0;
    for (const auto& t : m_tasks) {
        if (t.status == QStringLiteral("downloading") || t.status == QStringLiteral("queued")) ++c;
    }
    return c;
}

int DownloadManager::completedCount() const {
    int c = 0;
    for (const auto& t : m_tasks) {
        if (t.status == QStringLiteral("completed")) ++c;
    }
    return c;
}

double DownloadManager::offlineBytes() const {
    double sum = 0.0;
    for (const auto& t : m_tasks) {
        if (t.status == QStringLiteral("completed")) sum += static_cast<double>(t.totalBytes);
    }
    return sum;
}

QString DownloadManager::completedPathForTitle(qint64 titleId, int msgId) const {
    for (const auto& t : m_tasks) {
        if (t.status == QStringLiteral("completed") && t.titleId == titleId && (msgId <= 0 || t.msgId == msgId)) {
            if (QFile::exists(t.localPath)) return t.localPath;
        }
    }
    return {};
}

QString DownloadManager::enqueue(qint64 titleId, int msgId, const QString& title, const QString& fileName,
                                 const QString& qualityLabel, const QString& posterUrl,
                                 const QString& downloadUrl, const QStringList& mirrors) {
    for (const auto& existing : m_tasks) {
        if (existing.titleId == titleId && existing.msgId == msgId &&
            existing.status != QStringLiteral("failed")) {
            if (existing.status == QStringLiteral("paused")) {
                resume(existing.id);
            }
            return existing.id;
        }
    }

    const QString safeName = sanitizeFileName(fileName);
    const QString saveDir = m_config ? m_config->downloadDir() : (QDir::homePath() + QStringLiteral("/Videos/AuroraPlay"));
    QDir().mkpath(saveDir);

    QString destPath = QDir(saveDir).filePath(safeName);
    if (QFile::exists(destPath)) {
        const QFileInfo fi(safeName);
        destPath = QDir(saveDir).filePath(QStringLiteral("%1-%2.%3").arg(fi.completeBaseName()).arg(msgId > 0 ? msgId : QDateTime::currentSecsSinceEpoch()).arg(fi.suffix().isEmpty() ? QStringLiteral("mkv") : fi.suffix()));
    }

    DownloadTask t;
    t.id = QUuid::createUuid().toString(QUuid::WithoutBraces);
    t.titleId = titleId;
    t.msgId = msgId;
    t.title = title;
    t.fileName = safeName;
    t.qualityLabel = qualityLabel;
    t.posterUrl = posterUrl;
    t.downloadUrl = downloadUrl;
    t.mirrors = mirrors.isEmpty() && m_proxy ? m_proxy->allMirrorRoots() : mirrors;
    t.localPath = destPath;
    t.status = QStringLiteral("queued");

    m_tasks.prepend(t);
    scheduleSaveState(true);
    emit itemsChanged();
    startDownload(0);
    return t.id;
}

void DownloadManager::pause(const QString& id) {
    const int idx = indexById(id);
    if (idx < 0) return;
    if (m_tasks[idx].status != QStringLiteral("downloading") && m_tasks[idx].status != QStringLiteral("queued")) return;
    m_tasks[idx].status = QStringLiteral("paused");
    m_tasks[idx].speedBps = 0.0;
    m_speedTrackers.remove(id);
    if (m_worker && m_workerThread.isRunning()) {
        QMetaObject::invokeMethod(m_worker, "pauseTask", Qt::QueuedConnection, Q_ARG(QString, id));
    }
    scheduleSaveState(true);
    emit itemsChanged();
}

void DownloadManager::resume(const QString& id) {
    const int idx = indexById(id);
    if (idx < 0) return;
    if (m_tasks[idx].status == QStringLiteral("completed") || m_tasks[idx].status == QStringLiteral("downloading")) return;
    m_tasks[idx].error.clear();
    startDownload(idx);
}

void DownloadManager::cancelAndDelete(const QString& id) {
    const int idx = indexById(id);
    if (idx < 0) return;
    m_speedTrackers.remove(id);
    const DownloadTask removed = m_tasks.takeAt(idx);
    if (m_worker && m_workerThread.isRunning()) {
        QMetaObject::invokeMethod(m_worker, "cancelTask", Qt::QueuedConnection,
                                  Q_ARG(QString, id), Q_ARG(QString, removed.localPath));
    } else {
        QFile::remove(removed.localPath + QStringLiteral(".part"));
        QFile::remove(removed.localPath);
    }
    scheduleSaveState(true);
    emit itemsChanged();
}

void DownloadManager::revealInExplorer(const QString& id) const {
    const int idx = indexById(id);
    if (idx < 0) return;
    const QString target = QFile::exists(m_tasks[idx].localPath) ? m_tasks[idx].localPath : (m_tasks[idx].localPath + QStringLiteral(".part"));
#ifdef Q_OS_WIN
    if (QFile::exists(target)) {
        QProcess::startDetached(QStringLiteral("explorer.exe"), {QStringLiteral("/select,\"%1\"").arg(QDir::toNativeSeparators(target))});
        return;
    }
#endif
    QDesktopServices::openUrl(QUrl::fromLocalFile(QFileInfo(target).absolutePath()));
}

int DownloadManager::indexById(const QString& id) const {
    for (int i = 0; i < m_tasks.size(); ++i) {
        if (m_tasks.at(i).id == id) return i;
    }
    return -1;
}

void DownloadManager::startDownload(int idx) {
    if (idx < 0 || idx >= m_tasks.size()) return;
    auto& t = m_tasks[idx];
    t.status = QStringLiteral("downloading");
    t.error.clear();
    m_speedTrackers[t.id] = {t.downloadedBytes, QDateTime::currentMSecsSinceEpoch()};
    emit itemsChanged();

    if (!m_worker || !m_workerThread.isRunning()) return;
    QVariantMap spec;
    spec.insert(QStringLiteral("id"), t.id);
    spec.insert(QStringLiteral("download_url"), t.downloadUrl);
    spec.insert(QStringLiteral("mirrors"), t.mirrors);
    spec.insert(QStringLiteral("local_path"), t.localPath);
    spec.insert(QStringLiteral("total_bytes"), t.totalBytes);
    spec.insert(QStringLiteral("downloaded_bytes"), t.downloadedBytes);
    spec.insert(QStringLiteral("supports_range"), t.supportsRange);
    QVariantList segs;
    segs.reserve(t.segments.size());
    for (const auto& s : t.segments) {
        QVariantMap sm;
        sm.insert(QStringLiteral("start"), s.start);
        sm.insert(QStringLiteral("end"), s.end);
        sm.insert(QStringLiteral("downloaded"), s.downloaded);
        segs.append(sm);
    }
    spec.insert(QStringLiteral("segments"), segs);
    QMetaObject::invokeMethod(m_worker, "startTask", Qt::QueuedConnection, Q_ARG(QVariantMap, spec));
}

void DownloadManager::loadState() {
    if (!m_config) return;
    QFile f(m_config->downloadsStatePath());
    if (!f.open(QIODevice::ReadOnly)) return;
    const QJsonDocument doc = QJsonDocument::fromJson(f.readAll());
    if (!doc.isArray()) return;
    for (const QJsonValue& v : doc.array()) {
        if (!v.isObject()) continue;
        const QJsonObject o = v.toObject();
        DownloadTask t;
        t.id = o.value(QStringLiteral("id")).toString();
        t.titleId = static_cast<qint64>(o.value(QStringLiteral("title_id")).toDouble());
        t.msgId = o.value(QStringLiteral("msg_id")).toInt();
        t.title = o.value(QStringLiteral("title")).toString();
        t.fileName = o.value(QStringLiteral("file_name")).toString();
        t.qualityLabel = o.value(QStringLiteral("quality_label")).toString();
        t.posterUrl = o.value(QStringLiteral("poster_url")).toString();
        t.downloadUrl = o.value(QStringLiteral("download_url")).toString();
        for (const QJsonValue& mv : o.value(QStringLiteral("mirrors")).toArray()) t.mirrors.append(mv.toString());
        t.localPath = o.value(QStringLiteral("local_path")).toString();
        t.status = o.value(QStringLiteral("status")).toString(QStringLiteral("paused"));
        if (t.status == QStringLiteral("downloading") || t.status == QStringLiteral("queued")) {
            t.status = QStringLiteral("paused");
        }
        t.error = o.value(QStringLiteral("error")).toString();
        t.totalBytes = static_cast<qint64>(o.value(QStringLiteral("total_bytes")).toDouble());
        t.downloadedBytes = static_cast<qint64>(o.value(QStringLiteral("downloaded_bytes")).toDouble());
        t.supportsRange = o.value(QStringLiteral("supports_range")).toBool();
        for (const QJsonValue& sv : o.value(QStringLiteral("segments")).toArray()) {
            if (!sv.isObject()) continue;
            const QJsonObject so = sv.toObject();
            t.segments.append({
                static_cast<qint64>(so.value(QStringLiteral("start")).toDouble()),
                static_cast<qint64>(so.value(QStringLiteral("end")).toDouble()),
                static_cast<qint64>(so.value(QStringLiteral("downloaded")).toDouble()),
            });
        }
        if (!t.id.isEmpty()) m_tasks.append(t);
    }
}

QByteArray DownloadManager::serializeStateJson() const {
    QJsonArray arr;
    for (const auto& t : m_tasks) {
        QJsonObject o;
        o.insert(QStringLiteral("id"), t.id);
        o.insert(QStringLiteral("title_id"), t.titleId);
        o.insert(QStringLiteral("msg_id"), t.msgId);
        o.insert(QStringLiteral("title"), t.title);
        o.insert(QStringLiteral("file_name"), t.fileName);
        o.insert(QStringLiteral("quality_label"), t.qualityLabel);
        o.insert(QStringLiteral("poster_url"), t.posterUrl);
        o.insert(QStringLiteral("download_url"), t.downloadUrl);
        QJsonArray mArr;
        for (const QString& m : t.mirrors) mArr.append(m);
        o.insert(QStringLiteral("mirrors"), mArr);
        o.insert(QStringLiteral("local_path"), t.localPath);
        o.insert(QStringLiteral("status"), t.status);
        o.insert(QStringLiteral("error"), t.error);
        o.insert(QStringLiteral("total_bytes"), t.totalBytes);
        o.insert(QStringLiteral("downloaded_bytes"), t.downloadedBytes);
        o.insert(QStringLiteral("supports_range"), t.supportsRange);
        QJsonArray sArr;
        for (const auto& s : t.segments) {
            QJsonObject so;
            so.insert(QStringLiteral("start"), s.start);
            so.insert(QStringLiteral("end"), s.end);
            so.insert(QStringLiteral("downloaded"), s.downloaded);
            sArr.append(so);
        }
        o.insert(QStringLiteral("segments"), sArr);
        arr.append(o);
    }
    return QJsonDocument(arr).toJson(QJsonDocument::Indented);
}

void DownloadManager::scheduleSaveState(bool immediate) {
    if (!m_config) return;
    if (immediate && m_workerThread.isRunning() && m_worker) {
        m_saveDebounceTimer.stop();
        m_lastPersistMs = QDateTime::currentMSecsSinceEpoch();
        const QString path = m_config->downloadsStatePath();
        const QByteArray payload = serializeStateJson();
        QMetaObject::invokeMethod(m_worker, "writeStateFile", Qt::QueuedConnection,
                                  Q_ARG(QString, path), Q_ARG(QByteArray, payload));
        return;
    }
    if (!m_saveDebounceTimer.isActive()) {
        m_saveDebounceTimer.start();
    }
}

void DownloadManager::writeStateSync() const {
    if (!m_config) return;
    QSaveFile f(m_config->downloadsStatePath());
    if (f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        f.write(serializeStateJson());
        f.commit();
    }
}

#include "DownloadManager.moc"
