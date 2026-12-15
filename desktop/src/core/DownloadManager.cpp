#include "core/DownloadManager.hpp"
#include "core/AppConfigStore.hpp"
#include "core/LocalFailoverProxy.hpp"

#include <QDateTime>
#include <QDesktopServices>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QProcess>
#include <QRegularExpression>
#include <QSaveFile>
#include <QUrl>
#include <QUuid>

DownloadManager::DownloadManager(AppConfigStore* config, LocalFailoverProxy* proxy, QObject* parent)
    : QObject(parent), m_config(config), m_proxy(proxy) {
    m_nam.setTransferTimeout(30000);
    loadState();

    m_tickTimer.setInterval(750);
    connect(&m_tickTimer, &QTimer::timeout, this, [this]() {
        bool anyActive = false;
        const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
        for (int i = 0; i < m_tasks.size(); ++i) {
            auto& t = m_tasks[i];
            if (t.status != QStringLiteral("downloading")) continue;
            anyActive = true;
            auto& w = m_workers[t.id];
            if (w.lastTickMs > 0 && nowMs > w.lastTickMs) {
                const qint64 deltaB = qMax<qint64>(0, t.downloadedBytes - w.lastTickBytes);
                const double inst = (static_cast<double>(deltaB) * 1000.0) / static_cast<double>(nowMs - w.lastTickMs);
                t.speedBps = t.speedBps > 0.0 ? (t.speedBps * 0.5 + inst * 0.5) : inst;
            }
            w.lastTickBytes = t.downloadedBytes;
            w.lastTickMs = nowMs;
        }
        if (anyActive) {
            saveState();
            emit itemsChanged();
        }
    });
    m_tickTimer.start();
}

DownloadManager::~DownloadManager() {
    for (auto it = m_workers.begin(); it != m_workers.end(); ++it) {
        for (auto& r : it->replies) {
            if (r) r->abort();
        }
    }
    saveState();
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
    saveState();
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
    if (m_workers.contains(id)) {
        for (auto& r : m_workers[id].replies) {
            if (r) r->abort();
        }
        m_workers[id].replies.clear();
    }
    saveState();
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
    if (m_workers.contains(id)) {
        for (auto& r : m_workers[id].replies) {
            if (r) r->abort();
        }
        m_workers.remove(id);
    }
    const DownloadTask removed = m_tasks.takeAt(idx);
    QFile::remove(removed.localPath + QStringLiteral(".part"));
    QFile::remove(removed.localPath);
    saveState();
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

QString DownloadManager::resolveMirrorUrl(const DownloadTask& t, int mirrorIdx) const {
    if (t.mirrors.isEmpty()) return t.downloadUrl;
    const int n = t.mirrors.size();
    return LocalFailoverProxy::rewriteUrlToMirror(t.downloadUrl, t.mirrors.at(((mirrorIdx % n) + n) % n));
}

void DownloadManager::startDownload(int idx) {
    if (idx < 0 || idx >= m_tasks.size()) return;
    auto& t = m_tasks[idx];
    t.status = QStringLiteral("downloading");
    t.error.clear();
    m_workers[t.id].lastTickBytes = t.downloadedBytes;
    m_workers[t.id].lastTickMs = QDateTime::currentMSecsSinceEpoch();
    emit itemsChanged();

    if (!t.segments.isEmpty() && t.totalBytes > 0) {
        for (int s = 0; s < t.segments.size(); ++s) {
            const auto& seg = t.segments.at(s);
            if (seg.start + seg.downloaded <= seg.end) {
                launchSegmentWorker(t.id, s, s);
            }
        }
        return;
    }
    probeAndStartSegments(idx);
}

void DownloadManager::probeAndStartSegments(int idx) {
    if (idx < 0 || idx >= m_tasks.size()) return;
    const QString id = m_tasks[idx].id;
    QNetworkRequest req{QUrl(m_tasks[idx].downloadUrl)};
    req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
    req.setRawHeader("Range", "bytes=0-0");
    req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));

    QNetworkReply* reply = m_nam.get(req);
    m_workers[id].replies.append(reply);
    connect(reply, &QNetworkReply::metaDataChanged, this, [this, reply]() {
        // We only need headers cleanly from 0-0 probe; finish handler runs below
        Q_UNUSED(reply);
    });
    connect(reply, &QNetworkReply::finished, this, [this, reply, id]() {
        const int curIdx = indexById(id);
        if (curIdx < 0) {
            reply->deleteLater();
            return;
        }
        auto& t = m_tasks[curIdx];
        if (t.status != QStringLiteral("downloading")) {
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
            t.status = QStringLiteral("failed");
            t.error = reply->errorString();
            reply->deleteLater();
            saveState();
            emit itemsChanged();
            return;
        }
        reply->deleteLater();

        t.totalBytes = qMax<qint64>(0, total);
        t.supportsRange = supportsRange;
        t.downloadedBytes = 0;

        QFile partFile(t.localPath + QStringLiteral(".part"));
        QDir().mkpath(QFileInfo(partFile).absolutePath());
        if (!partFile.open(QIODevice::ReadWrite | QIODevice::Truncate)) {
            t.status = QStringLiteral("failed");
            t.error = QStringLiteral("Cannot open output file for writing");
            saveState();
            emit itemsChanged();
            return;
        }
        if (t.totalBytes > 0) {
            partFile.resize(t.totalBytes);
        }
        partFile.close();

        const int conns = (t.supportsRange && t.totalBytes >= 4 * 1024 * 1024) ? 4 : 1;
        t.segments = planSegments(t.totalBytes > 0 ? t.totalBytes : 1, conns);
        if (t.totalBytes == 0) {
            t.segments = {{0, -1, 0}};
        }
        saveState();
        for (int s = 0; s < t.segments.size(); ++s) {
            launchSegmentWorker(id, s, s);
        }
    });
}

void DownloadManager::launchSegmentWorker(const QString& taskId, int segIdx, int mirrorOffset) {
    const int idx = indexById(taskId);
    if (idx < 0) return;
    auto& t = m_tasks[idx];
    if (t.status != QStringLiteral("downloading") || segIdx < 0 || segIdx >= t.segments.size()) return;

    const auto& seg = t.segments.at(segIdx);
    const qint64 reqStart = seg.start + seg.downloaded;
    if (seg.end >= 0 && reqStart > seg.end) return;

    const QString url = resolveMirrorUrl(t, mirrorOffset);
    QNetworkRequest req{QUrl(url)};
    req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
    req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));
    if (t.supportsRange && seg.end >= 0) {
        req.setRawHeader("Range", QStringLiteral("bytes=%1-%2").arg(reqStart).arg(seg.end).toUtf8());
    }

    QNetworkReply* reply = m_nam.get(req);
    reply->setReadBufferSize(512 * 1024);
    m_workers[taskId].replies.append(reply);

    auto* retries = new int(0);
    connect(reply, &QNetworkReply::readyRead, this, [this, reply, taskId, segIdx]() {
        const int curIdx = indexById(taskId);
        if (curIdx < 0) return;
        auto& task = m_tasks[curIdx];
        if (task.status != QStringLiteral("downloading") || segIdx >= task.segments.size()) return;
        const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        if (code >= 400) return;

        const QByteArray chunk = reply->readAll();
        if (chunk.isEmpty()) return;

        auto& segRef = task.segments[segIdx];
        const qint64 writePos = segRef.start + segRef.downloaded;
        QFile f(task.localPath + QStringLiteral(".part"));
        if (!f.open(QIODevice::ReadWrite)) return;
        f.seek(writePos);
        const qint64 written = f.write(chunk);
        f.close();
        if (written > 0) {
            segRef.downloaded += written;
            task.downloadedBytes += written;
        }
    });

    connect(reply, &QNetworkReply::finished, this, [this, reply, taskId, segIdx, mirrorOffset, retries]() {
        const int retryCount = *retries;
        delete retries;
        const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QNetworkReply::NetworkError netErr = reply->error();
        const QString errStr = reply->errorString();
        reply->deleteLater();

        const int curIdx = indexById(taskId);
        if (curIdx < 0) return;
        auto& task = m_tasks[curIdx];
        if (task.status != QStringLiteral("downloading")) return;

        const auto& segRef = task.segments.at(segIdx);
        const bool segDone = (segRef.end < 0 && netErr == QNetworkReply::NoError && code < 400) ||
                             (segRef.end >= 0 && (segRef.start + segRef.downloaded > segRef.end));
        if (!segDone) {
            if (retryCount < 6 && netErr != QNetworkReply::OperationCanceledError) {
                QTimer::singleShot(800, this, [this, taskId, segIdx, mirrorOffset]() {
                    launchSegmentWorker(taskId, segIdx, mirrorOffset + 1);
                });
                return;
            }
            task.status = QStringLiteral("failed");
            task.error = errStr.isEmpty() ? QStringLiteral("Segment download interrupted (HTTP %1)").arg(code) : errStr;
            pause(taskId);
            const int fIdx = indexById(taskId);
            if (fIdx >= 0) {
                m_tasks[fIdx].status = QStringLiteral("failed");
                m_tasks[fIdx].error = task.error;
            }
            saveState();
            emit itemsChanged();
            return;
        }

        // Check whether all segments finished
        bool allComplete = true;
        for (const auto& s : task.segments) {
            if (s.end >= 0 && s.start + s.downloaded <= s.end) {
                allComplete = false;
                break;
            }
        }
        if (allComplete) {
            const QString partPath = task.localPath + QStringLiteral(".part");
            QFile::remove(task.localPath);
            QFile::rename(partPath, task.localPath);
            if (task.totalBytes <= 0) {
                task.totalBytes = QFileInfo(task.localPath).size();
            }
            task.downloadedBytes = task.totalBytes;
            task.status = QStringLiteral("completed");
            task.speedBps = 0.0;
            m_workers.remove(taskId);
            saveState();
            emit itemsChanged();
            emit downloadCompleted(task.id, task.localPath);
        }
    });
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

void DownloadManager::saveState() const {
    if (!m_config) return;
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
    QSaveFile f(m_config->downloadsStatePath());
    if (f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        f.write(QJsonDocument(arr).toJson(QJsonDocument::Indented));
        f.commit();
    }
}
