#include "core/DriveController.hpp"

#include "core/AppConfigStore.hpp"
#include "core/DpapiVault.hpp"
#include "core/PersonalChannelController.hpp"

#include <QDesktopServices>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkReply>
#include <QNetworkRequest>
#include <QProcess>
#include <QUrl>
#include <QUrlQuery>

DriveController::DriveController(AppConfigStore* config, QObject* parent)
    : QObject(parent), m_config(config) {
    m_pollTimer.setInterval(3000);
    connect(&m_pollTimer, &QTimer::timeout, this, [this]() {
        if (!m_daemonConnected) return;
        refreshStatus();
        refreshTransfers();
    });

    m_setupPollTimer.setInterval(1200);
    connect(&m_setupPollTimer, &QTimer::timeout, this, &DriveController::pollSetupStatus);

    m_attachRetryTimer.setInterval(700);
    m_attachRetryTimer.setSingleShot(true);
    connect(&m_attachRetryTimer, &QTimer::timeout, this, [this]() {
        if (readLockfile()) {
            refreshAll();
        }
    });

    if (m_config) {
        m_channelId = m_config->driveChannelId();
        m_channelTitle = m_config->driveChannelTitle();
        m_configured = (m_channelId > 0);
        refreshPersonalReuseHint();
    }
}

QString DriveController::driveDataDirForConfig(const QString& configDir) {
    return QDir(QDir(configDir).filePath(QStringLiteral(".."))).filePath(QStringLiteral("drive"));
}

bool DriveController::parseDaemonLockJson(const QByteArray& raw, int* portOut, QString* tokenOut) {
    const QJsonDocument doc = QJsonDocument::fromJson(raw.trimmed());
    if (!doc.isObject()) return false;
    const QJsonObject obj = doc.object();
    const int port = obj.value(QStringLiteral("port")).toInt(0);
    const QString tok = obj.value(QStringLiteral("token")).toString().trimmed();
    if (port <= 0 || port > 65535 || tok.isEmpty()) return false;
    if (portOut) *portOut = port;
    if (tokenOut) *tokenOut = tok;
    return true;
}

bool DriveController::isIsolatedDriveChannel(qint64 driveChannelId, qint64 personalChannelId) {
    if (driveChannelId <= 0) return false;
    return !(personalChannelId > 0 && driveChannelId == personalChannelId);
}

QString DriveController::driveLetter() const {
    return m_config ? m_config->driveLetter() : QStringLiteral("Z");
}

void DriveController::setDriveLetter(const QString& letter) {
    if (!m_config) return;
    m_config->setDriveLetter(letter);
    emit settingsChanged();
}

int DriveController::cacheCapGb() const {
    return m_config ? m_config->driveCacheCapGb() : 5;
}

void DriveController::setCacheCapGb(int gb) {
    if (!m_config) return;
    m_config->setDriveCacheCapGb(gb);
    emit settingsChanged();
}

bool DriveController::exposeBranchesRo() const {
    return m_config ? m_config->driveExposeBranchesRo() : false;
}

void DriveController::setExposeBranchesRo(bool on) {
    if (!m_config) return;
    m_config->setDriveExposeBranchesRo(on);
    emit settingsChanged();
}

bool DriveController::splitForSpeed() const {
    return m_config ? m_config->driveSplitForSpeed() : false;
}

void DriveController::setSplitForSpeed(bool on) {
    if (!m_config) return;
    m_config->setDriveSplitForSpeed(on);
    emit settingsChanged();
    if (m_daemonConnected) {
        QJsonObject body;
        body.insert(QStringLiteral("split_for_speed"), on);
        requestJson("POST", QStringLiteral("/v1/drive/split-mode"), body,
                    [this, on](const QJsonObject&, const QString& err) {
            if (!err.isEmpty()) emit toastRequested(err);
            else emit toastRequested(on
                ? QStringLiteral("Parallel split enabled: files > 64 MB split across bots for speed.")
                : QStringLiteral("Single-file mode enabled: files up to 1.9 GB upload unsplit."));
        });
    }
}

int DriveController::debounceSec() const {
    return m_config ? m_config->driveDebounceSec() : 7;
}

void DriveController::setDebounceSec(int sec) {
    if (!m_config) return;
    m_config->setDriveDebounceSec(sec);
    emit settingsChanged();
}

bool DriveController::autoMount() const {
    return m_config ? m_config->driveAutoMount() : false;
}

void DriveController::setAutoMount(bool on) {
    if (!m_config) return;
    m_config->setDriveAutoMount(on);
    emit settingsChanged();
}

bool DriveController::setupActive() const {
    return m_setupStage != QStringLiteral("idle") &&
           m_setupStage != QStringLiteral("completed") &&
           m_setupStage != QStringLiteral("failed") &&
           m_setupStage != QStringLiteral("cancelled");
}

void DriveController::refreshPersonalReuseHint() {
    if (!m_config) return;
    DpapiVault::Secrets pSec;
    if (DpapiVault::loadSecrets(m_config->configDir(), &pSec)) {
        m_personalBotCount = pSec.botTokens.size();
        m_hasSavedPersonalSession = !pSec.userSessionB64.isEmpty();
    } else {
        m_personalBotCount = 0;
        m_hasSavedPersonalSession = false;
    }
}

bool DriveController::readLockfile() {
    if (!m_config) return false;
    const QString lockPath = QDir(driveDataDirForConfig(m_config->configDir())).filePath(QStringLiteral("daemon.json"));
    QFile f(lockPath);
    if (!f.open(QIODevice::ReadOnly)) return false;
    int port = 0;
    QString tok;
    if (!parseDaemonLockJson(f.readAll(), &port, &tok)) return false;
    m_daemonPort = port;
    m_daemonToken = tok;
    return true;
}

void DriveController::spawnDaemonDetached() {
    if (!m_config) return;
    const QString exe = PersonalChannelController::sidecarExecutablePath();
    if (!QFile::exists(exe)) {
        m_lastError = QStringLiteral("personal-proxy.exe not found beside AuroraPlay.exe");
        emit stateChanged();
        return;
    }
    const QString dataDir = QDir::cleanPath(driveDataDirForConfig(m_config->configDir()));
    QDir().mkpath(dataDir);
    if (!QProcess::startDetached(exe, {QStringLiteral("--daemon"), QStringLiteral("--data-dir"), dataDir})) {
        m_lastError = QStringLiteral("Failed launching personal-proxy.exe --daemon");
        emit stateChanged();
        return;
    }
    m_spawnedRecently = true;
    m_attachRetryTimer.start();
}

void DriveController::ensureDaemonAttached() {
    refreshPersonalReuseHint();
    if (readLockfile()) {
        requestJson("GET", QStringLiteral("/v1/control/health"), {},
                    [this](const QJsonObject&, const QString& err) {
            if (!err.isEmpty()) {
                m_daemonConnected = false;
                emit stateChanged();
                spawnDaemonDetached();
                return;
            }
            m_daemonConnected = true;
            m_lastError.clear();
            emit stateChanged();
            m_pollTimer.start();
            if (m_hasPendingSetup) {
                dispatchPendingSetup();
            }
            refreshAll();
        });
        return;
    }
    spawnDaemonDetached();
}

void DriveController::quitDaemon() {
    if (!m_daemonConnected) return;
    requestJson("POST", QStringLiteral("/v1/control/shutdown"), {},
                [this](const QJsonObject&, const QString&) {
        m_daemonConnected = false;
        m_mounted = false;
        m_mountPath.clear();
        m_pollTimer.stop();
        emit stateChanged();
        emit toastRequested(QStringLiteral("AuroraDrive background daemon stopped and unmounted cleanly."));
    });
}

void DriveController::requestJson(const QByteArray& method, const QString& path,
                                  const QJsonObject& body,
                                  std::function<void(const QJsonObject&, const QString&)> cb) {
    if (m_daemonPort <= 0 || m_daemonToken.isEmpty()) {
        if (cb) cb({}, QStringLiteral("Drive daemon not connected"));
        return;
    }
    QNetworkRequest req(QUrl(QStringLiteral("http://127.0.0.1:%1%2").arg(m_daemonPort).arg(path)));
    req.setRawHeader("X-Sidecar-Token", m_daemonToken.toUtf8());
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    req.setTransferTimeout(25000);

    QNetworkReply* reply = nullptr;
    if (method == "GET") reply = m_nam.get(req);
    else if (method == "DELETE") reply = m_nam.deleteResource(req);
    else reply = m_nam.post(req, QJsonDocument(body).toJson(QJsonDocument::Compact));

    connect(reply, &QNetworkReply::finished, this, [reply, cb]() {
        const QByteArray raw = reply->readAll();
        const QJsonDocument doc = QJsonDocument::fromJson(raw);
        const QJsonObject obj = doc.isObject() ? doc.object() : QJsonObject();
        if (reply->error() != QNetworkReply::NoError && obj.isEmpty()) {
            if (cb) cb({}, reply->errorString());
        } else if (obj.contains(QStringLiteral("ok")) && !obj.value(QStringLiteral("ok")).toBool()) {
            if (cb) cb(obj, obj.value(QStringLiteral("error")).toString(QStringLiteral("Drive request failed")));
        } else {
            if (cb) cb(obj, QString());
        }
        reply->deleteLater();
    });
}

void DriveController::refreshAll() {
    if (!readLockfile() && !m_daemonConnected) {
        ensureDaemonAttached();
        return;
    }
    m_daemonConnected = true;
    m_pollTimer.start();
    refreshStatus();
    refreshDaemonStatus();
    refreshWebClientStatus();
    refreshTree(m_currentPath, m_showingTrash);
    refreshDrafts();
    refreshTransfers();
    if (m_hasPendingSetup) {
        dispatchPendingSetup();
    }
}

void DriveController::refreshStatus() {
    requestJson("GET", QStringLiteral("/v1/drive/status"), {},
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) {
            m_daemonConnected = false;
            emit stateChanged();
            return;
        }
        m_daemonConnected = true;
        m_configured = obj.value(QStringLiteral("configured")).toBool(false);
        m_ready = obj.value(QStringLiteral("ready")).toBool(false);
        m_channelId = obj.value(QStringLiteral("channel_id")).toVariant().toLongLong();
        m_channelTitle = obj.value(QStringLiteral("channel_title")).toString();
        m_e2eEnabled = obj.value(QStringLiteral("e2e_enabled")).toBool(false);
        m_unlocked = obj.value(QStringLiteral("unlocked")).toBool(true);
        m_syncPaused = obj.value(QStringLiteral("sync_paused")).toBool(false);
        m_pendingDrafts = obj.value(QStringLiteral("pending_drafts")).toInt(0);
        m_pendingUploads = obj.value(QStringLiteral("pending_uploads")).toInt(0);
        m_uploadingCount = obj.value(QStringLiteral("uploading_count")).toInt(0);
        m_fileCount = obj.value(QStringLiteral("file_count")).toInt(0);
        m_folderCount = obj.value(QStringLiteral("folder_count")).toInt(0);
        m_totalStoredBytes = obj.value(QStringLiteral("total_bytes")).toVariant().toLongLong();
        const quint64 rev = obj.value(QStringLiteral("index_rev")).toVariant().toULongLong();
        const bool draftDirty = (m_lastPendingDrafts >= 0 && m_pendingDrafts != m_lastPendingDrafts);
        const bool treeDirty = (rev != m_lastIndexRev && m_lastIndexRev != 0) ||
                               (m_lastPendingUploads >= 0 && m_pendingUploads != m_lastPendingUploads) ||
                               (m_lastUploadingCount >= 0 && m_uploadingCount != m_lastUploadingCount);
        m_lastIndexRev = rev;
        m_lastPendingUploads = m_pendingUploads;
        m_lastUploadingCount = m_uploadingCount;
        m_lastPendingDrafts = m_pendingDrafts;
        m_cacheUsedBytes = obj.value(QStringLiteral("cache_used")).toVariant().toLongLong();
        m_cacheCapBytes = obj.value(QStringLiteral("cache_cap")).toVariant().toLongLong();
        m_botCount = obj.value(QStringLiteral("bot_count")).toInt(0);
        m_botStatuses = obj.value(QStringLiteral("bots")).toArray().toVariantList();
        const QJsonObject mt = obj.value(QStringLiteral("mount")).toObject();
        m_mounted = mt.value(QStringLiteral("mounted")).toBool(false);
        m_mountPath = mt.value(QStringLiteral("mount_path")).toString();
        m_lastError = obj.value(QStringLiteral("last_error")).toString();
        if (m_config && m_channelId > 0) {
            m_config->setDriveChannelId(m_channelId);
            m_config->setDriveChannelTitle(m_channelTitle);
            m_config->setDriveEnabled(true);
        }
        adjustPollCadence();
        emit stateChanged();
        if (treeDirty) {
            refreshTree(m_currentPath, m_showingTrash);
        }
        if (treeDirty || draftDirty) {
            refreshDrafts();
        }
    });
}

void DriveController::refreshDaemonStatus() {
    requestJson("GET", QStringLiteral("/v1/drive/daemon"), {},
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        m_autostart = obj.value(QStringLiteral("autostart")).toBool(false);
        m_syncPaused = obj.value(QStringLiteral("sync_paused")).toBool(false);
        emit stateChanged();
    });
}

void DriveController::refreshWebClientStatus() {
    requestJson("GET", QStringLiteral("/v1/drive/webclient-status"), {},
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        const QJsonObject wc = obj.value(QStringLiteral("webclient")).toObject();
        m_webClientRunning = wc.value(QStringLiteral("service_running")).toBool(false);
        m_webClientLimitBytes = wc.value(QStringLiteral("file_size_limit_bytes")).toVariant().toULongLong();
        m_webClientNeedsRaise = wc.value(QStringLiteral("needs_limit_raise")).toBool(true);
        emit stateChanged();
    });
}

void DriveController::refreshTree(const QString& path, bool includeTrashed) {
    const QString target = includeTrashed ? QStringLiteral("__trash__")
                                          : (path.trimmed().isEmpty() ? m_currentPath : path.trimmed());
    if (!includeTrashed) m_currentPath = target.startsWith(QLatin1Char('/')) ? target : (QLatin1Char('/') + target);
    m_showingTrash = includeTrashed;

    QUrlQuery q;
    q.addQueryItem(QStringLiteral("path"), includeTrashed ? QStringLiteral("__trash__") : m_currentPath);
    q.addQueryItem(QStringLiteral("include_trashed"), includeTrashed ? QStringLiteral("1") : QStringLiteral("0"));
    requestJson("GET", QStringLiteral("/v1/drive/tree?") + q.toString(QUrl::FullyEncoded), {},
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        m_folders = obj.value(QStringLiteral("folders")).toArray().toVariantList();
        m_files = obj.value(QStringLiteral("files")).toArray().toVariantList();
        m_pendingDrafts = obj.value(QStringLiteral("pending_drafts")).toInt(m_pendingDrafts);
        emit treeChanged();
        emit stateChanged();
    });
}

void DriveController::refreshDrafts() {
    requestJson("GET", QStringLiteral("/v1/drive/drafts"), {},
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        m_drafts = obj.value(QStringLiteral("drafts")).toArray().toVariantList();
        m_pendingDrafts = m_drafts.size();
        emit draftsChanged();
        emit stateChanged();
    });
}

void DriveController::mergeAllDrafts() {
    requestJson("POST", QStringLiteral("/v1/drive/drafts/merge-all"), {},
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        const int merged = obj.value(QStringLiteral("merged")).toInt(0);
        emit toastRequested(merged > 0
            ? QStringLiteral("Merged %1 draft(s) \u2192 main (instant 0-byte swap)").arg(merged)
            : QStringLiteral("No pending drafts to merge."));
        refreshTree(m_currentPath, m_showingTrash);
        refreshDrafts();
        refreshStatus();
    });
}

void DriveController::adjustPollCadence() {
    const int desired = (m_hasActiveTransfers || m_pendingUploads > 0 || m_uploadingCount > 0) ? 750 : 3000;
    if (m_pollTimer.interval() != desired) {
        m_pollTimer.setInterval(desired);
    }
}

void DriveController::refreshTransfers() {
    requestJson("GET", QStringLiteral("/v1/drive/transfers"), {},
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        const bool hadActive = m_hasActiveTransfers;
        m_transfers = obj.value(QStringLiteral("transfers")).toArray().toVariantList();

        int activeCount = 0;
        qint64 doneSum = 0;
        qint64 totalSum = 0;
        qint64 speedSum = 0;
        for (const QVariant& v : m_transfers) {
            const QVariantMap m = v.toMap();
            const QString st = m.value(QStringLiteral("state")).toString();
            if (st == QStringLiteral("running") || st == QStringLiteral("queued") || st == QStringLiteral("cooldown")) {
                activeCount++;
                const qint64 tot = m.value(QStringLiteral("total_bytes")).toLongLong();
                const qint64 dn = m.value(QStringLiteral("done_bytes")).toLongLong();
                if (tot > 0) {
                    totalSum += tot;
                    doneSum += qBound<qint64>(0, dn, tot);
                }
                if (st == QStringLiteral("running")) {
                    speedSum += qMax<qint64>(0, m.value(QStringLiteral("speed_bps")).toLongLong());
                }
            }
        }
        m_activeTransferCount = activeCount;
        m_hasActiveTransfers = (activeCount > 0);
        m_totalTransferSpeedBps = speedSum;
        m_overallUploadProgress = (totalSum > 0) ? qBound(0.0, double(doneSum) / double(totalSum), 1.0) : 0.0;
        adjustPollCadence();
        emit transfersChanged();
        if (hadActive && !m_hasActiveTransfers) {
            refreshTree(m_currentPath, m_showingTrash);
            refreshStatus();
        }
    });
}

void DriveController::clearFinishedTransfers() {
    requestJson("POST", QStringLiteral("/v1/drive/transfers/clear"), {},
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        refreshTransfers();
    });
}

void DriveController::mountDrive() {
    ensureDaemonAttached();
    QJsonObject body;
    body.insert(QStringLiteral("letter"), driveLetter());
    body.insert(QStringLiteral("expose_branches_ro"), exposeBranchesRo());
    body.insert(QStringLiteral("debounce_sec"), debounceSec());
    m_busy = true;
    emit stateChanged();
    requestJson("POST", QStringLiteral("/v1/drive/mount"), body,
                [this](const QJsonObject& obj, const QString& err) {
        m_busy = false;
        if (!err.isEmpty()) {
            m_lastError = err;
            emit toastRequested(err);
        } else {
            m_mounted = true;
            m_mountPath = obj.value(QStringLiteral("mount_path")).toString();
            emit toastRequested(QStringLiteral("Mounted AuroraDrive at %1").arg(m_mountPath));
        }
        emit stateChanged();
    });
}

void DriveController::unmountDrive() {
    requestJson("POST", QStringLiteral("/v1/drive/unmount"), {},
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        m_mounted = false;
        m_mountPath.clear();
        emit toastRequested(QStringLiteral("Unmounted AuroraDrive"));
        emit stateChanged();
    });
}

void DriveController::openMountInExplorer() {
    if (!m_mounted || m_mountPath.isEmpty()) {
        emit toastRequested(QStringLiteral("Mount AuroraDrive first to open it in Explorer."));
        return;
    }
    QDesktopServices::openUrl(QUrl::fromLocalFile(m_mountPath));
}

void DriveController::setAutostart(bool enable) {
    QJsonObject body;
    body.insert(QStringLiteral("enable"), enable);
    requestJson("POST", QStringLiteral("/v1/drive/autostart"), body,
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        m_autostart = obj.value(QStringLiteral("autostart")).toBool(false);
        emit toastRequested(m_autostart ? QStringLiteral("Enabled AuroraDrive background startup.")
                                        : QStringLiteral("Disabled AuroraDrive startup."));
        emit stateChanged();
    });
}

void DriveController::setSyncPaused(bool paused) {
    QJsonObject body;
    body.insert(QStringLiteral("paused"), paused);
    requestJson("POST", QStringLiteral("/v1/drive/sync-pause"), body,
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        m_syncPaused = obj.value(QStringLiteral("sync_paused")).toBool(false);
        emit stateChanged();
    });
}

void DriveController::raiseWebClientLimit() {
    requestJson("POST", QStringLiteral("/v1/drive/raise-webclient-limit"), {},
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) emit toastRequested(err);
        else emit toastRequested(m_webClientRunning
            ? QStringLiteral("Accept the Windows UAC prompt to raise WebDAV limit to ~4 GB.")
            : QStringLiteral("Accept the Windows UAC prompt to start WebClient and raise WebDAV limit to ~4 GB."));
        QTimer::singleShot(3000, this, &DriveController::refreshWebClientStatus);
    });
}

void DriveController::unlockVault(const QString& passphrase) {
    QJsonObject body;
    body.insert(QStringLiteral("passphrase"), passphrase);
    requestJson("POST", QStringLiteral("/v1/drive/unlock"), body,
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        m_unlocked = true;
        m_e2eEnabled = true;
        emit toastRequested(QStringLiteral("AuroraDrive encryption unlocked."));
        emit stateChanged();
    });
}

void DriveController::lockVault() {
    requestJson("POST", QStringLiteral("/v1/drive/lock"), {},
                [this](const QJsonObject&, const QString&) {
        m_unlocked = false;
        emit toastRequested(QStringLiteral("AuroraDrive encryption locked."));
        emit stateChanged();
    });
}

void DriveController::mkdir(const QString& path) {
    QJsonObject body;
    body.insert(QStringLiteral("path"), path.trimmed());
    requestJson("POST", QStringLiteral("/v1/drive/mkdir"), body,
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        refreshTree(m_currentPath, m_showingTrash);
    });
}

void DriveController::uploadLocalPaths(const QStringList& localPaths, const QString& branch,
                                       const QString& note, bool encrypt) {
    for (const QString& raw : localPaths) {
        QString lp = raw.trimmed();
        if (lp.startsWith(QStringLiteral("file:"))) {
            lp = QUrl(lp).toLocalFile();
        }
        if (lp.isEmpty() || !QFileInfo::exists(lp)) continue;
        const QString base = QFileInfo(lp).fileName();
        const QString remote = (m_currentPath == QStringLiteral("/") ? QStringLiteral("/") : (m_currentPath + QLatin1Char('/'))) + base;
        QJsonObject body;
        body.insert(QStringLiteral("local_path"), lp);
        body.insert(QStringLiteral("remote_path"), remote);
        if (!branch.trimmed().isEmpty()) body.insert(QStringLiteral("branch"), branch.trimmed());
        if (!note.trimmed().isEmpty()) body.insert(QStringLiteral("note"), note.trimmed());
        body.insert(QStringLiteral("encrypt"), encrypt || m_e2eEnabled);
        body.insert(QStringLiteral("async"), true);
        requestJson("POST", QStringLiteral("/v1/drive/upload"), body,
                    [this, base](const QJsonObject& obj, const QString& err) {
            if (!err.isEmpty()) {
                emit toastRequested(QStringLiteral("Upload failed (%1): %2").arg(base, err));
                refreshTransfers();
                return;
            }
            if (obj.value(QStringLiteral("queued")).toBool(false)) {
                m_hasActiveTransfers = true;
                adjustPollCadence();
                emit toastRequested(QStringLiteral("Uploading %1...").arg(base));
            } else if (obj.value(QStringLiteral("deduped")).toBool(false)) {
                emit toastRequested(QStringLiteral("Deduped %1 instantly (0 bytes uploaded)").arg(base));
            } else {
                emit toastRequested(QStringLiteral("Uploaded %1 to branch %2").arg(base, obj.value(QStringLiteral("branch")).toString()));
            }
            refreshTransfers();
            refreshStatus();
        });
    }
}

void DriveController::downloadCommitToFolder(const QString& commitId, const QString& fileName, const QString& dstDir) {
    if (m_daemonPort <= 0 || m_daemonToken.isEmpty() || commitId.trimmed().isEmpty()) return;
    QNetworkRequest req(QUrl(QStringLiteral("http://127.0.0.1:%1/v1/drive/download/%2").arg(m_daemonPort).arg(commitId)));
    req.setRawHeader("X-Sidecar-Token", m_daemonToken.toUtf8());
    QNetworkReply* reply = m_nam.get(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply, fileName, dstDir]() {
        if (reply->error() != QNetworkReply::NoError) {
            emit toastRequested(QStringLiteral("Download failed: ") + reply->errorString());
            reply->deleteLater();
            return;
        }
        QDir().mkpath(dstDir);
        const QString outPath = QDir(dstDir).filePath(fileName);
        QFile f(outPath);
        if (f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
            f.write(reply->readAll());
            f.close();
            emit toastRequested(QStringLiteral("Saved %1").arg(outPath));
        }
        reply->deleteLater();
    });
}

void DriveController::checkoutBranch(const QString& commitId, const QString& branch) {
    QJsonObject body;
    body.insert(QStringLiteral("commit_id"), commitId);
    body.insert(QStringLiteral("branch"), branch);
    requestJson("POST", QStringLiteral("/v1/drive/branch/checkout"), body,
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        const QString lp = obj.value(QStringLiteral("local_path")).toString();
        emit toastRequested(QStringLiteral("Checked out to %1").arg(lp));
        QDesktopServices::openUrl(QUrl::fromLocalFile(QFileInfo(lp).absolutePath()));
    });
}

void DriveController::mergeBranch(const QString& path, const QString& branch) {
    QJsonObject body;
    body.insert(QStringLiteral("path"), path);
    body.insert(QStringLiteral("branch"), branch);
    requestJson("POST", QStringLiteral("/v1/drive/branch/merge"), body,
                [this, branch](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        emit toastRequested(QStringLiteral("Merged %1 \u2192 main (instant 0-byte swap)").arg(branch));
        refreshTree(m_currentPath, m_showingTrash);
        refreshDrafts();
        refreshStatus();
    });
}

void DriveController::dropBranch(const QString& path, const QString& branch) {
    QJsonObject body;
    body.insert(QStringLiteral("path"), path);
    body.insert(QStringLiteral("branch"), branch);
    requestJson("POST", QStringLiteral("/v1/drive/branch/drop"), body,
                [this, branch](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        emit toastRequested(QStringLiteral("Discarded draft branch %1").arg(branch));
        refreshTree(m_currentPath, m_showingTrash);
        refreshDrafts();
        refreshStatus();
    });
}

void DriveController::trashFile(const QString& path) {
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("path"), path);
    requestJson("DELETE", QStringLiteral("/v1/drive/file?") + q.toString(QUrl::FullyEncoded), {},
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) emit toastRequested(err);
        else emit toastRequested(QStringLiteral("Moved to Trash (Telegram blobs preserved until GC)"));
        refreshTree(m_currentPath, m_showingTrash);
    });
}

void DriveController::restoreFile(const QString& path) {
    QJsonObject body;
    body.insert(QStringLiteral("path"), path);
    requestJson("POST", QStringLiteral("/v1/drive/file/restore"), body,
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) emit toastRequested(err);
        else emit toastRequested(QStringLiteral("Restored file from Trash"));
        refreshTree(m_currentPath, m_showingTrash);
    });
}

void DriveController::runGarbageCollect(bool emptyTrash, bool keepHistory) {
    QJsonObject body;
    body.insert(QStringLiteral("empty_trash"), emptyTrash);
    body.insert(QStringLiteral("keep_history"), keepHistory);
    requestJson("POST", QStringLiteral("/v1/drive/gc"), body,
                [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        emit toastRequested(QStringLiteral("GC complete: removed %1 blob(s), deleted %2 Telegram message(s).")
                                .arg(obj.value(QStringLiteral("removed_blobs")).toInt(0))
                                .arg(obj.value(QStringLiteral("deleted_messages")).toInt(0)));
        refreshTree(m_currentPath, m_showingTrash);
        refreshStatus();
    });
}

void DriveController::syncIndex() {
    requestJson("POST", QStringLiteral("/v1/drive/sync"), {},
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) emit toastRequested(err);
        else emit toastRequested(QStringLiteral("AuroraDrive index synced."));
        refreshTree(m_currentPath, m_showingTrash);
        refreshStatus();
    });
}

void DriveController::clearCache() {
    requestJson("POST", QStringLiteral("/v1/drive/cache/clear"), {},
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) emit toastRequested(err);
        else emit toastRequested(QStringLiteral("Cleared local SSD cache."));
        refreshStatus();
    });
}

void DriveController::applyConfigureAndPersist(int apiId, const QString& apiHash, qint64 driveChannelId,
                                               const QString& driveTitle, const QStringList& tokens,
                                               bool e2eEnabled, const QString& passphrase, bool rememberPassphrase) {
    if (!m_config) return;
    const qint64 movieCh = m_config->personalChannelId();
    if (!isIsolatedDriveChannel(driveChannelId, movieCh)) {
        m_setupError = QStringLiteral("AuroraDrive must use a separate private channel — cannot reuse your Personal Mode movie channel.");
        emit setupChanged();
        emit toastRequested(m_setupError);
        return;
    }

    QJsonObject vault;
    vault.insert(QStringLiteral("api_id"), apiId);
    vault.insert(QStringLiteral("api_hash"), apiHash.trimmed());
    vault.insert(QStringLiteral("drive_channel_id"), driveChannelId);
    vault.insert(QStringLiteral("drive_channel_title"), driveTitle.trimmed());
    vault.insert(QStringLiteral("forbidden_personal_channel_id"), movieCh);
    vault.insert(QStringLiteral("bot_tokens"), QJsonArray::fromStringList(tokens));
    vault.insert(QStringLiteral("cache_cap_gb"), cacheCapGb());
    vault.insert(QStringLiteral("e2e_enabled"), e2eEnabled);
    if (e2eEnabled && rememberPassphrase && !passphrase.isEmpty()) {
        vault.insert(QStringLiteral("auto_unlock_passphrase"), passphrase);
    }
    vault.insert(QStringLiteral("drive_letter"), driveLetter());
    vault.insert(QStringLiteral("auto_mount"), autoMount());
    vault.insert(QStringLiteral("expose_branches_ro"), exposeBranchesRo());
    vault.insert(QStringLiteral("split_for_speed"), splitForSpeed());
    vault.insert(QStringLiteral("debounce_sec"), debounceSec());

    QJsonObject vReq;
    vReq.insert(QStringLiteral("vault"), vault);
    requestJson("POST", QStringLiteral("/v1/drive/vault"), vReq,
                [this, apiId, apiHash, driveChannelId, driveTitle, movieCh, tokens, e2eEnabled, passphrase](const QJsonObject&, const QString& vErr) {
        if (!vErr.isEmpty()) {
            m_setupError = vErr;
            emit setupChanged();
            emit toastRequested(vErr);
            return;
        }
        QJsonObject cfg;
        cfg.insert(QStringLiteral("api_id"), apiId);
        cfg.insert(QStringLiteral("api_hash"), apiHash.trimmed());
        cfg.insert(QStringLiteral("drive_channel_id"), driveChannelId);
        cfg.insert(QStringLiteral("drive_channel_title"), driveTitle.trimmed());
        cfg.insert(QStringLiteral("forbidden_personal_channel_id"), movieCh);
        cfg.insert(QStringLiteral("bot_tokens"), QJsonArray::fromStringList(tokens));
        cfg.insert(QStringLiteral("cache_cap_gb"), cacheCapGb());
        cfg.insert(QStringLiteral("e2e_enabled"), e2eEnabled);
        cfg.insert(QStringLiteral("split_for_speed"), splitForSpeed());
        if (e2eEnabled && !passphrase.isEmpty()) {
            cfg.insert(QStringLiteral("passphrase"), passphrase);
        }
        m_busy = true;
        emit stateChanged();
        requestJson("POST", QStringLiteral("/v1/drive/configure"), cfg,
                    [this, driveChannelId, driveTitle](const QJsonObject&, const QString& err) {
            m_busy = false;
            if (!err.isEmpty()) {
                m_lastError = err;
                m_setupError = err;
                emit setupChanged();
                emit toastRequested(err);
                emit stateChanged();
                return;
            }
            m_config->setDriveEnabled(true);
            m_config->setDriveChannelId(driveChannelId);
            m_config->setDriveChannelTitle(driveTitle);
            m_lastError.clear();
            refreshAll();
            emit setupCompleted(driveChannelId, driveTitle);
            emit toastRequested(QStringLiteral("AuroraDrive ready on private channel \"%1\"!").arg(driveTitle));
        });
    });
}

void DriveController::configureManual(int apiId, const QString& apiHash, qint64 driveChannelId,
                                      const QString& driveTitle, const QStringList& botTokens,
                                      bool reusePersonalBots, bool e2eEnabled,
                                      const QString& passphrase, bool rememberPassphrase) {
    if (!m_config) return;
    DpapiVault::Secrets pSec;
    DpapiVault::loadSecrets(m_config->configDir(), &pSec);
    const int effApiId = apiId > 0 ? apiId : (pSec.apiId > 0 ? pSec.apiId : m_config->personalApiIdOverride());
    const QString effApiHash = !apiHash.trimmed().isEmpty() ? apiHash.trimmed() : pSec.apiHash;

    QStringList tokens;
    if (reusePersonalBots) tokens.append(pSec.botTokens);
    for (const QString& raw : botTokens) {
        const QString c = raw.trimmed();
        if (!c.isEmpty() && !tokens.contains(c)) tokens.append(c);
    }
    if (effApiId <= 0 || effApiHash.isEmpty() || tokens.isEmpty()) {
        emit toastRequested(QStringLiteral("Enter API ID, API Hash, and at least one bot token (or reuse Personal Mode bots)."));
        return;
    }
    ensureDaemonAttached();
    applyConfigureAndPersist(effApiId, effApiHash, driveChannelId,
                             driveTitle.trimmed().isEmpty() ? QStringLiteral("AuroraDrive Vault") : driveTitle.trimmed(),
                             tokens, e2eEnabled, passphrase, rememberPassphrase);
}

void DriveController::startDriveAutoSetup(const QString& mode, int apiId, const QString& apiHash,
                                          const QString& phone, const QString& channelTitle,
                                          int botCount, bool reusePersonalBots,
                                          const QString& bridgeBotUsername,
                                          bool e2eEnabled, const QString& passphrase,
                                          bool rememberPassphrase,
                                          bool useSavedSession) {
    if (!m_config) return;
    DpapiVault::Secrets pSec;
    DpapiVault::loadSecrets(m_config->configDir(), &pSec);
    const int effApiId = apiId > 0 ? apiId : (pSec.apiId > 0 ? pSec.apiId : m_config->personalApiIdOverride());
    const QString effApiHash = !apiHash.trimmed().isEmpty() ? apiHash.trimmed() : pSec.apiHash;
    if (effApiId <= 0 || effApiHash.isEmpty()) {
        m_setupError = QStringLiteral("Enter your Telegram API ID and API Hash first.");
        emit setupChanged();
        return;
    }

    const bool reusingBots = reusePersonalBots && !pSec.botTokens.isEmpty();
    const int requestedBots = reusingBots ? qBound(0, botCount, 4) : qBound(1, botCount, 4);
    const bool usingSaved = useSavedSession && !pSec.userSessionB64.isEmpty();

    QJsonObject body;
    body.insert(QStringLiteral("action"), QStringLiteral("drive_setup"));
    body.insert(QStringLiteral("mode"), usingSaved ? QStringLiteral("session")
                                                   : (mode.trimmed().toLower() == QStringLiteral("phone") ? QStringLiteral("phone") : QStringLiteral("qr")));
    body.insert(QStringLiteral("api_id"), effApiId);
    body.insert(QStringLiteral("api_hash"), effApiHash);
    body.insert(QStringLiteral("phone"), phone.trimmed());
    body.insert(QStringLiteral("channel_title"), channelTitle.trimmed().isEmpty() ? QStringLiteral("AuroraDrive Vault") : channelTitle.trimmed());
    body.insert(QStringLiteral("forbidden_channel_id"), m_config->personalChannelId());
    body.insert(QStringLiteral("bridge_bot_username"), bridgeBotUsername.trimmed());
    body.insert(QStringLiteral("bot_count"), requestedBots);
    body.insert(QStringLiteral("keep_session"), usingSaved);
    if (reusingBots) {
        // Loopback IPC only — Go resolves usernames and promotes existing bots directly with ZERO /newbot calls.
        body.insert(QStringLiteral("existing_bot_tokens"), QJsonArray::fromStringList(pSec.botTokens));
    }
    if (usingSaved) {
        body.insert(QStringLiteral("saved_session"), pSec.userSessionB64);
    }

    m_pendingSetupBody = body;
    m_pendingApiId = effApiId;
    m_pendingApiHash = effApiHash;
    m_pendingReusePersonal = reusingBots;
    m_pendingE2E = e2eEnabled;
    m_pendingPassphrase = passphrase;
    m_pendingRememberPass = rememberPassphrase;
    m_hasPendingSetup = true;

    m_setupStage = QStringLiteral("starting");
    m_setupMessage = (reusingBots && requestedBots == 0)
                         ? QStringLiteral("Creating private Drive channel & adding your %1 existing Personal bot(s) (0 new bots)...")
                               .arg(pSec.botTokens.size())
                         : QStringLiteral("Starting Drive setup daemon...");
    m_setupError.clear();
    m_setupQrRows.clear();
    m_setupChannels.clear();
    m_setupBots.clear();
    m_setupWarnings.clear();
    emit setupChanged();

    ensureDaemonAttached();
    if (m_daemonConnected) {
        dispatchPendingSetup();
    }
}

void DriveController::dispatchPendingSetup() {
    if (!m_hasPendingSetup || !m_daemonConnected) return;
    m_hasPendingSetup = false;
    const QJsonObject body = m_pendingSetupBody;
    m_pendingSetupBody = QJsonObject();
    requestJson("POST", QStringLiteral("/v1/control/auth/start"), body,
                [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            m_setupStage = QStringLiteral("failed");
            m_setupError = err;
            emit setupChanged();
            return;
        }
        m_setupPollTimer.start();
        pollSetupStatus();
    });
}

void DriveController::pollSetupStatus() {
    if (m_setupPollBusy || !m_daemonConnected) return;
    m_setupPollBusy = true;
    requestJson("GET", QStringLiteral("/v1/control/auth/status"), {},
                [this](const QJsonObject& obj, const QString& err) {
        m_setupPollBusy = false;
        if (!err.isEmpty()) return;
        const QJsonObject st = obj.value(QStringLiteral("status")).toObject();
        m_setupStage = st.value(QStringLiteral("stage")).toString(QStringLiteral("idle"));
        m_setupMessage = st.value(QStringLiteral("message")).toString();
        m_setupError = st.value(QStringLiteral("error")).toString();
        QStringList qr;
        for (const QJsonValue& v : st.value(QStringLiteral("qr_rows")).toArray()) qr.append(v.toString());
        m_setupQrRows = qr;
        m_setupChannels = st.value(QStringLiteral("discovered_channels")).toArray().toVariantList();
        m_setupBots = st.value(QStringLiteral("discovered_bots")).toArray().toVariantList();
        QStringList warns;
        for (const QJsonValue& v : st.value(QStringLiteral("warnings")).toArray()) warns.append(v.toString());
        m_setupWarnings = warns;
        emit setupChanged();

        if (!setupActive()) m_setupPollTimer.stop();
        if (m_setupStage == QStringLiteral("completed") && st.value(QStringLiteral("has_claimable")).toBool(false)) {
            claimSetupResult();
        }
    });
}

void DriveController::claimSetupResult() {
    if (m_setupClaimBusy || !m_daemonConnected) return;
    m_setupClaimBusy = true;
    requestJson("POST", QStringLiteral("/v1/control/auth/claim"), {},
                [this](const QJsonObject& obj, const QString& err) {
        m_setupClaimBusy = false;
        if (!err.isEmpty()) {
            m_setupError = err;
            emit setupChanged();
            return;
        }
        const qint64 chId = obj.value(QStringLiteral("channel_id")).toVariant().toLongLong();
        const QString chTitle = obj.value(QStringLiteral("channel_title")).toString();
        const int promotedCnt = obj.value(QStringLiteral("promoted_existing_bots")).toArray().size();
        const int newCnt = obj.value(QStringLiteral("bot_tokens")).toArray().size();
        QStringList tokens;
        if (m_pendingReusePersonal && m_config) {
            DpapiVault::Secrets pSec;
            if (DpapiVault::loadSecrets(m_config->configDir(), &pSec)) {
                tokens.append(pSec.botTokens);
            }
        }
        for (const QJsonValue& v : obj.value(QStringLiteral("bot_tokens")).toArray()) {
            const QString t = v.toString().trimmed();
            if (!t.isEmpty() && !tokens.contains(t)) tokens.append(t);
        }
        if (promotedCnt > 0 && newCnt == 0) {
            emit toastRequested(QStringLiteral("Added %1 existing Personal bot(s) to \"%2\" — zero new bots needed!").arg(promotedCnt).arg(chTitle));
        }
        for (const QJsonValue& wv : obj.value(QStringLiteral("warnings")).toArray()) {
            const QString w = wv.toString().trimmed();
            if (!w.isEmpty()) emit toastRequested(w);
        }
        applyConfigureAndPersist(m_pendingApiId, m_pendingApiHash, chId, chTitle, tokens,
                                 m_pendingE2E, m_pendingPassphrase, m_pendingRememberPass);
        m_pendingApiHash.clear();
        m_pendingPassphrase.clear();
    });
}

void DriveController::confirmDriveAutoSelection(qint64 channelId, bool createNewChannel,
                                                const QString& channelTitle,
                                                const QStringList& reuseBotUsernames,
                                                int targetBotCount) {
    QJsonObject body;
    body.insert(QStringLiteral("channel_id"), channelId);
    body.insert(QStringLiteral("create_new_channel"), createNewChannel);
    body.insert(QStringLiteral("channel_title"), channelTitle.trimmed());
    body.insert(QStringLiteral("reuse_bot_usernames"), QJsonArray::fromStringList(reuseBotUsernames));
    body.insert(QStringLiteral("target_bot_count"), qBound(1, targetBotCount, 20));
    requestJson("POST", QStringLiteral("/v1/control/auth/confirm"), body, nullptr);
}

void DriveController::submitDriveAutoCode(const QString& code) {
    QJsonObject body;
    body.insert(QStringLiteral("code"), code.trimmed());
    requestJson("POST", QStringLiteral("/v1/control/auth/code"), body, nullptr);
}

void DriveController::submitDriveAutoPassword(const QString& password) {
    QJsonObject body;
    body.insert(QStringLiteral("password"), password);
    requestJson("POST", QStringLiteral("/v1/control/auth/password"), body, nullptr);
}

void DriveController::cancelDriveAutoSetup() {
    m_hasPendingSetup = false;
    m_setupPollTimer.stop();
    m_setupStage = QStringLiteral("cancelled");
    m_setupMessage = QStringLiteral("Drive setup cancelled.");
    m_setupQrRows.clear();
    m_setupChannels.clear();
    m_setupBots.clear();
    if (m_daemonConnected) {
        requestJson("POST", QStringLiteral("/v1/control/auth/cancel"), {}, nullptr);
    }
    emit setupChanged();
}

void DriveController::resetSetupFeedback() {
    if (setupActive()) return;
    m_setupStage = QStringLiteral("idle");
    m_setupMessage.clear();
    m_setupError.clear();
    m_setupWarnings.clear();
    m_setupQrRows.clear();
    m_setupChannels.clear();
    m_setupBots.clear();
    emit setupChanged();
}

void DriveController::clearDriveConfig() {
    if (m_daemonConnected) {
        QJsonObject body;
        body.insert(QStringLiteral("clear"), true);
        requestJson("POST", QStringLiteral("/v1/drive/vault"), body, nullptr);
        unmountDrive();
    }
    if (m_config) {
        m_config->setDriveEnabled(false);
        m_config->setDriveChannelId(0);
        m_config->setDriveChannelTitle(QString());
    }
    m_configured = false;
    m_ready = false;
    m_channelId = 0;
    m_channelTitle.clear();
    m_botCount = 0;
    m_botStatuses.clear();
    m_folders.clear();
    m_files.clear();
    emit stateChanged();
    emit treeChanged();
}
