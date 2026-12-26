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

namespace {
QByteArray safeReplyReadAll(QNetworkReply* reply) {
    return (reply && reply->isOpen() && reply->isReadable()) ? reply->readAll() : QByteArray();
}

void disconnectAndAbortReply(QNetworkReply* reply, QObject* receiver) {
    if (!reply) return;
    if (receiver) {
        QObject::disconnect(reply, nullptr, receiver, nullptr);
    }
    QObject::disconnect(reply, &QNetworkReply::readyRead, nullptr, nullptr);
    QObject::disconnect(reply, &QNetworkReply::metaDataChanged, nullptr, nullptr);
    QObject::disconnect(reply, &QNetworkReply::finished, nullptr, nullptr);
    if (reply->isRunning()) {
        reply->abort();
    }
    reply->deleteLater();
}
} // namespace

class DownloadTaskListModel : public QAbstractListModel {
    Q_OBJECT
public:
    enum Roles {
        IdRole = Qt::UserRole + 1,
        TitleIdRole,
        MsgIdRole,
        TitleRole,
        FileNameRole,
        QualityLabelRole,
        PosterUrlRole,
        LocalPathRole,
        StatusRole,
        ErrorRole,
        TotalBytesRole,
        DownloadedBytesRole,
        SpeedBpsRole,
        ProgressRole
    };

    explicit DownloadTaskListModel(DownloadManager* manager)
        : QAbstractListModel(manager), m_mgr(manager) {}

    int rowCount(const QModelIndex& parent = QModelIndex()) const override {
        if (parent.isValid() || !m_mgr) return 0;
        return m_mgr->m_tasks.size();
    }

    QVariant data(const QModelIndex& index, int role = Qt::DisplayRole) const override {
        if (!m_mgr || !index.isValid()) return {};
        const int row = index.row();
        if (row < 0 || row >= m_mgr->m_tasks.size()) return {};
        const auto& t = m_mgr->m_tasks.at(row);
        switch (role) {
        case IdRole: return t.id;
        case TitleIdRole: return t.titleId;
        case MsgIdRole: return t.msgId;
        case TitleRole: return t.title;
        case FileNameRole: return t.fileName;
        case QualityLabelRole: return t.qualityLabel;
        case PosterUrlRole: return t.posterUrl;
        case LocalPathRole: return t.localPath;
        case StatusRole: return t.status;
        case ErrorRole: return t.error;
        case TotalBytesRole: return t.totalBytes;
        case DownloadedBytesRole: return t.downloadedBytes;
        case SpeedBpsRole: return t.speedBps;
        case ProgressRole:
            return (t.totalBytes > 0)
                       ? qBound(0.0, static_cast<double>(t.downloadedBytes) / static_cast<double>(t.totalBytes), 1.0)
                       : 0.0;
        default:
            return {};
        }
    }

    QHash<int, QByteArray> roleNames() const override {
        return {
            {IdRole, "id"},
            {TitleIdRole, "title_id"},
            {MsgIdRole, "msg_id"},
            {TitleRole, "title"},
            {FileNameRole, "file_name"},
            {QualityLabelRole, "quality_label"},
            {PosterUrlRole, "poster_url"},
            {LocalPathRole, "local_path"},
            {StatusRole, "status"},
            {ErrorRole, "error"},
            {TotalBytesRole, "total_bytes"},
            {DownloadedBytesRole, "downloaded_bytes"},
            {SpeedBpsRole, "speed_bps"},
            {ProgressRole, "progress"},
        };
    }

    void notifyInsertRange(int first, int last) { beginInsertRows(QModelIndex(), first, last); }
    void notifyInsertEnd() { endInsertRows(); }
    void notifyRemoveStart(int row) { beginRemoveRows(QModelIndex(), row, row); }
    void notifyRemoveEnd() { endRemoveRows(); }
    void notifyRowChanged(int row, const QList<int>& roles) {
        if (!m_mgr || row < 0 || row >= m_mgr->m_tasks.size()) return;
        const QModelIndex idx = index(row, 0);
        emit dataChanged(idx, idx, roles);
    }

private:
    DownloadManager* m_mgr = nullptr;
};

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

        bool canResume = !sess->segments.isEmpty() && sess->totalBytes > 0 && sess->supportsRange;
        if (canResume && sess->downloadedBytes > 0 && !QFile::exists(sess->partPath)) {
            canResume = false;
        }
        if (canResume) {
            for (const auto& seg : sess->segments) {
                if (seg.end < 0) {
                    canResume = false;
                    break;
                }
            }
        }

        if (canResume) {
            if (!openPersistentPartFile(sess)) {
                m_sessions.remove(id);
                emit taskFailed(id, QStringLiteral("Cannot open output file for writing"));
                return;
            }
            int launched = 0;
            for (int s = 0; s < sess->segments.size(); ++s) {
                const auto& seg = sess->segments.at(s);
                if (seg.start + seg.downloaded <= seg.end) {
                    launchSegment(sess, s, s, 0);
                    ++launched;
                }
            }
            if (launched > 0) {
                return;
            }
            if (sess->partFile && sess->partFile->size() >= sess->totalBytes) {
                finalizeCompletedSession(sess);
                return;
            }
            if (sess->partFile) {
                sess->partFile->close();
                sess->partFile.reset();
            }
        }

        probeAndStart(sess, 0, 0);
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

    static bool isWorkerMirrorRoot(const Session& s, const QString& root) {
        if (root.isEmpty()) return false;
        for (const QString& m : s.mirrors) {
            if (LocalFailoverProxy::normalizeOriginRoot(m).compare(root, Qt::CaseInsensitive) == 0) {
                return true;
            }
        }
        return false;
    }

    static QString resolveMirrorUrl(const Session& s, int mirrorIdx, bool allowCoordFallback = false) {
        const QString origRoot = LocalFailoverProxy::normalizeOriginRoot(s.downloadUrl);
        if (s.mirrors.isEmpty() || (allowCoordFallback && !origRoot.isEmpty())) {
            const bool isCoord = !origRoot.isEmpty() && !isWorkerMirrorRoot(s, origRoot);
            return LocalFailoverProxy::rewriteUrlToOrigin(s.downloadUrl, origRoot, isCoord);
        }
        const int n = s.mirrors.size();
        const QString chosenRoot = LocalFailoverProxy::normalizeOriginRoot(s.mirrors.at(((mirrorIdx % n) + n) % n));
        if (chosenRoot.isEmpty()) {
            const bool isCoord = !origRoot.isEmpty() && !isWorkerMirrorRoot(s, origRoot);
            return LocalFailoverProxy::rewriteUrlToOrigin(s.downloadUrl, origRoot, isCoord);
        }
        return LocalFailoverProxy::rewriteUrlToOrigin(s.downloadUrl, chosenRoot, false);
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
            const auto repliesCopy = sess->replies;
            sess->replies.clear();
            for (const auto& r : repliesCopy) {
                if (r) {
                    disconnectAndAbortReply(r.data(), this);
                }
            }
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

    void startSegmentsFromProbe(const std::shared_ptr<Session>& sess, qint64 total, bool supportsRange) {
        if (sess->aborted) return;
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
    }

    void probeAndStart(const std::shared_ptr<Session>& sess, int mirrorOffset = 0, int retryCount = 0) {
        if (sess->aborted) return;
        const bool useCoordFallback = !sess->mirrors.isEmpty() && retryCount >= sess->mirrors.size();
        const QString probeUrl = resolveMirrorUrl(*sess, mirrorOffset, useCoordFallback);
        QNetworkRequest req{QUrl(probeUrl)};
        req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
        req.setRawHeader("Range", "bytes=0-0");
        req.setHeader(QNetworkRequest::UserAgentHeader,
                      QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));

        QNetworkReply* reply = m_nam->get(req);
        sess->replies.append(reply);
        auto handled = std::make_shared<bool>(false);

        connect(reply, &QNetworkReply::metaDataChanged, this, [this, sess, reply, handled]() {
            if (*handled || sess->aborted) return;
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code <= 0 || (code >= 300 && code < 400)) return;

            if (code == 200) {
                *handled = true;
                const QVariant cl = reply->header(QNetworkRequest::ContentLengthHeader);
                const qint64 total = (cl.isValid() && cl.toLongLong() > 0) ? cl.toLongLong() : 0;
                sess->replies.removeOne(reply);
                disconnectAndAbortReply(reply, this);
                startSegmentsFromProbe(sess, total, false);
                return;
            }

            if (code == 206 && reply->hasRawHeader("Content-Range")) {
                qint64 crStart = 0;
                qint64 crEnd = -1;
                qint64 crTotal = -1;
                if (LocalFailoverProxy::parseContentRange(QString::fromUtf8(reply->rawHeader("Content-Range")),
                                                          &crStart, &crEnd, &crTotal) && crEnd > 0) {
                    // Server sent more than the requested 0-0 probe byte; abort immediately.
                    *handled = true;
                    sess->replies.removeOne(reply);
                    disconnectAndAbortReply(reply, this);
                    const bool supportsRange = (crTotal > 0);
                    startSegmentsFromProbe(sess, supportsRange ? crTotal : 0, supportsRange);
                }
            }
        });

        connect(reply, &QNetworkReply::readyRead, this, [sess, reply, handled]() {
            if (*handled || sess->aborted) return;
            (void)safeReplyReadAll(reply);
        });

        connect(reply, &QNetworkReply::finished, this, [this, sess, reply, mirrorOffset, retryCount, handled]() {
            sess->replies.removeOne(reply);
            if (*handled || sess->aborted) {
                reply->deleteLater();
                return;
            }

            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const QNetworkReply::NetworkError netErr = reply->error();
            const QString errStr = reply->errorString();
            qint64 total = -1;
            bool supportsRange = false;

            if (code == 206 && reply->hasRawHeader("Content-Range")) {
                qint64 crStart = 0;
                qint64 crEnd = -1;
                qint64 crTotal = -1;
                if (LocalFailoverProxy::parseContentRange(QString::fromUtf8(reply->rawHeader("Content-Range")),
                                                          &crStart, &crEnd, &crTotal) && crTotal > 0) {
                    total = crTotal;
                    supportsRange = true;
                }
            } else if (code == 200) {
                const QVariant cl = reply->header(QNetworkRequest::ContentLengthHeader);
                if (cl.isValid() && cl.toLongLong() > 0) {
                    total = cl.toLongLong();
                }
            }
            reply->deleteLater();

            const bool httpFailure = (code >= 400) || (code == 0 && netErr != QNetworkReply::NoError);
            if ((netErr != QNetworkReply::NoError && code != 206 && code != 200) || httpFailure) {
                const int maxRetries = sess->mirrors.isEmpty() ? 1 : sess->mirrors.size();
                if (retryCount < maxRetries &&
                    netErr != QNetworkReply::OperationCanceledError &&
                    code != 401 && code != 403) {
                    QTimer::singleShot(300, this, [this, sess, mirrorOffset, retryCount]() {
                        probeAndStart(sess, mirrorOffset + 1, retryCount + 1);
                    });
                    return;
                }
                const QString id = sess->id;
                const QString err = errStr.isEmpty()
                                        ? QStringLiteral("Download probe failed (HTTP %1)").arg(code)
                                        : errStr;
                cleanupSession(id, false);
                emit taskFailed(id, err);
                return;
            }

            startSegmentsFromProbe(sess, total, supportsRange);
        });
    }

    bool appendChunkToSegment(const std::shared_ptr<Session>& sess, int segIdx, const QByteArray& rawChunk) {
        if (rawChunk.isEmpty()) return true;
        if (sess->aborted || segIdx < 0 || segIdx >= sess->segments.size() || !sess->partFile || !sess->partFile->isOpen()) {
            return false;
        }
        auto& segRef = sess->segments[segIdx];
        QByteArray toWrite = rawChunk;
        if (segRef.end >= 0) {
            const qint64 remaining = (segRef.end - (segRef.start + segRef.downloaded)) + 1;
            if (remaining <= 0) return true;
            if (toWrite.size() > remaining) {
                toWrite = toWrite.left(static_cast<int>(remaining));
            }
        }
        const qint64 writePos = segRef.start + segRef.downloaded;
        if (!sess->partFile->seek(writePos)) {
            const QString id = sess->id;
            cleanupSession(id, false);
            emit taskFailed(id, QStringLiteral("Failed seeking output file"));
            return false;
        }
        const qint64 written = sess->partFile->write(toWrite);
        if (written != toWrite.size() || written < 0) {
            const QString id = sess->id;
            cleanupSession(id, false);
            emit taskFailed(id, QStringLiteral("Disk write failed (disk full or I/O error)"));
            return false;
        }
        segRef.downloaded += written;
        sess->downloadedBytes += written;
        if (sess->progressClock.elapsed() >= 250) {
            sess->progressClock.restart();
            emit taskProgress(sess->id, sess->downloadedBytes, serializeSegments(sess->segments));
        }
        return true;
    }

    void handleRangeRejected(const std::shared_ptr<Session>& sess, int segIdx, int mirrorOffset, int retryCount, qint64 contentLen) {
        if (sess->aborted) return;
        if (!sess->mirrors.isEmpty() && retryCount + 1 < sess->mirrors.size()) {
            QTimer::singleShot(100, this, [this, sess, segIdx, mirrorOffset, retryCount]() {
                launchSegment(sess, segIdx, mirrorOffset + 1, retryCount + 1);
            });
            return;
        }

        // All worker mirrors (or the origin) ignored Range: reset cleanly to single-stream download.
        const auto repliesCopy = sess->replies;
        sess->replies.clear();
        for (const auto& r : repliesCopy) {
            if (r) {
                disconnectAndAbortReply(r.data(), this);
            }
        }
        if (sess->partFile) {
            if (sess->partFile->isOpen()) {
                sess->partFile->close();
            }
            sess->partFile.reset();
        }
        QFile::remove(sess->partPath);
        if (!openPersistentPartFile(sess)) {
            const QString id = sess->id;
            cleanupSession(id, false);
            emit taskFailed(id, QStringLiteral("Cannot open output file for writing"));
            return;
        }

        sess->supportsRange = false;
        sess->downloadedBytes = 0;
        if (sess->totalBytes <= 0 && contentLen > 0) {
            sess->totalBytes = contentLen;
        }
        sess->segments = {{0, sess->totalBytes > 0 ? sess->totalBytes - 1 : -1, 0}};
        emit taskMetadataReady(sess->id, sess->totalBytes, false, serializeSegments(sess->segments));
        launchSegment(sess, 0, mirrorOffset, 0);
    }

    void finalizeCompletedSession(const std::shared_ptr<Session>& sess) {
        const QString id = sess->id;
        const QString partPath = sess->partPath;
        const QString localPath = sess->localPath;
        qint64 finalBytes = sess->totalBytes;
        cleanupSession(id, false);

        if (QFile::exists(localPath) && !QFile::remove(localPath)) {
            emit taskFailed(id, QStringLiteral("Failed finalizing downloaded file"));
            return;
        }
        if (!QFile::rename(partPath, localPath)) {
            emit taskFailed(id, QStringLiteral("Failed finalizing downloaded file"));
            return;
        }
        if (finalBytes <= 0) {
            finalBytes = QFileInfo(localPath).size();
        }
        emit taskCompleted(id, finalBytes);
    }

    void launchSegment(const std::shared_ptr<Session>& sess, int segIdx, int mirrorOffset, int retryCount) {
        if (sess->aborted || segIdx < 0 || segIdx >= sess->segments.size()) return;
        const auto& seg = sess->segments.at(segIdx);
        const qint64 reqStart = seg.start + seg.downloaded;
        if (seg.end >= 0 && reqStart > seg.end) return;

        const bool useCoordFallback = !sess->mirrors.isEmpty() && retryCount >= sess->mirrors.size();
        const QString url = resolveMirrorUrl(*sess, mirrorOffset, useCoordFallback);
        QNetworkRequest req{QUrl(url)};
        req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
        req.setHeader(QNetworkRequest::UserAgentHeader,
                      QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));
        if (sess->supportsRange && seg.end >= 0) {
            req.setRawHeader("Range", QStringLiteral("bytes=%1-%2").arg(reqStart).arg(seg.end).toUtf8());
        }

        QNetworkReply* reply = m_nam->get(req);
        reply->setReadBufferSize(512 * 1024);
        sess->replies.append(reply);
        auto rangeRejected = std::make_shared<bool>(false);

        connect(reply, &QNetworkReply::metaDataChanged, this, [this, sess, reply, segIdx, mirrorOffset, retryCount, rangeRejected]() {
            if (*rangeRejected || sess->aborted || segIdx >= sess->segments.size()) return;
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code <= 0 || (code >= 300 && code < 400)) return;

            const auto& segRef = sess->segments.at(segIdx);
            if (sess->supportsRange && segRef.end >= 0) {
                bool badRange = (code == 200);
                if (code == 206 && reply->hasRawHeader("Content-Range")) {
                    qint64 crStart = 0;
                    qint64 crEnd = -1;
                    qint64 crTotal = -1;
                    const qint64 expectedStart = segRef.start + segRef.downloaded;
                    if (LocalFailoverProxy::parseContentRange(QString::fromUtf8(reply->rawHeader("Content-Range")),
                                                              &crStart, &crEnd, &crTotal) &&
                        crStart != expectedStart) {
                        badRange = true;
                    }
                }
                if (badRange) {
                    *rangeRejected = true;
                    const qint64 contentLen = reply->header(QNetworkRequest::ContentLengthHeader).toLongLong();
                    sess->replies.removeOne(reply);
                    disconnectAndAbortReply(reply, this);
                    handleRangeRejected(sess, segIdx, mirrorOffset, retryCount, contentLen);
                }
            }
        });

        connect(reply, &QNetworkReply::readyRead, this, [this, sess, reply, segIdx, rangeRejected]() {
            if (*rangeRejected || sess->aborted || segIdx >= sess->segments.size() || !sess->partFile || !sess->partFile->isOpen()) {
                return;
            }
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code >= 400) {
                (void)safeReplyReadAll(reply);
                return;
            }
            if (sess->supportsRange && sess->segments.at(segIdx).end >= 0 && code != 206) {
                return;
            }
            const QByteArray chunk = safeReplyReadAll(reply);
            appendChunkToSegment(sess, segIdx, chunk);
        });

        connect(reply, &QNetworkReply::finished, this, [this, sess, reply, segIdx, mirrorOffset, retryCount, rangeRejected]() {
            sess->replies.removeOne(reply);
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const QNetworkReply::NetworkError netErr = reply->error();
            const QString errStr = reply->errorString();

            if (*rangeRejected || sess->aborted || segIdx >= sess->segments.size()) {
                reply->deleteLater();
                return;
            }

            if (code > 0 && code < 400) {
                const bool validRangeStatus = !(sess->supportsRange && sess->segments.at(segIdx).end >= 0 && code != 206);
                if (validRangeStatus) {
                    const QByteArray tail = safeReplyReadAll(reply);
                    if (!tail.isEmpty() && !appendChunkToSegment(sess, segIdx, tail)) {
                        reply->deleteLater();
                        return;
                    }
                }
            }
            reply->deleteLater();

            const auto& segRef = sess->segments.at(segIdx);
            const bool segDone = (segRef.end < 0 && netErr == QNetworkReply::NoError && code > 0 && code < 400) ||
                                 (segRef.end >= 0 && (segRef.start + segRef.downloaded > segRef.end));
            if (!segDone) {
                if (retryCount < 6 && netErr != QNetworkReply::OperationCanceledError) {
                    if (!sess->supportsRange) {
                        sess->segments[segIdx].downloaded = 0;
                        sess->downloadedBytes = 0;
                        if (sess->partFile && sess->partFile->isOpen()) {
                            sess->partFile->resize(0);
                        }
                    }
                    QTimer::singleShot(800, this, [this, sess, segIdx, mirrorOffset, retryCount]() {
                        launchSegment(sess, segIdx, mirrorOffset + 1, retryCount + 1);
                    });
                    return;
                }
                const QString id = sess->id;
                const QString err = errStr.isEmpty()
                                        ? QStringLiteral("Segment download interrupted (HTTP %1)").arg(code)
                                        : errStr;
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
                finalizeCompletedSession(sess);
            }
        });
    }

    QNetworkAccessManager* m_nam = nullptr;
    QHash<QString, std::shared_ptr<Session>> m_sessions;
};

DownloadManager::DownloadManager(AppConfigStore* config, LocalFailoverProxy* proxy, QObject* parent)
    : QObject(parent), m_config(config), m_proxy(proxy) {
    m_tasksModel = new DownloadTaskListModel(this);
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
        if (m_tasksModel) {
            m_tasksModel->notifyRowChanged(idx, {
                DownloadTaskListModel::TotalBytesRole,
                DownloadTaskListModel::DownloadedBytesRole,
                DownloadTaskListModel::ProgressRole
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
        if (m_tasksModel) {
            m_tasksModel->notifyRowChanged(idx, {
                DownloadTaskListModel::DownloadedBytesRole,
                DownloadTaskListModel::ProgressRole
            });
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
        if (m_tasksModel) {
            m_tasksModel->notifyRowChanged(idx, {
                DownloadTaskListModel::TotalBytesRole,
                DownloadTaskListModel::DownloadedBytesRole,
                DownloadTaskListModel::StatusRole,
                DownloadTaskListModel::SpeedBpsRole,
                DownloadTaskListModel::ProgressRole
            });
        }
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
        if (m_tasksModel) {
            m_tasksModel->notifyRowChanged(idx, {
                DownloadTaskListModel::StatusRole,
                DownloadTaskListModel::ErrorRole,
                DownloadTaskListModel::SpeedBpsRole
            });
        }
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
            if (m_tasksModel) {
                m_tasksModel->notifyRowChanged(i, {
                    DownloadTaskListModel::DownloadedBytesRole,
                    DownloadTaskListModel::ProgressRole,
                    DownloadTaskListModel::SpeedBpsRole
                });
            }
        }
        if (anyActive && nowMs - m_lastPersistMs >= 5000) {
            scheduleSaveState();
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

QAbstractListModel* DownloadManager::tasksModel() const {
    return m_tasksModel;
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

    if (m_tasksModel) m_tasksModel->notifyInsertRange(0, 0);
    m_tasks.prepend(t);
    if (m_tasksModel) m_tasksModel->notifyInsertEnd();
    scheduleSaveState(true);
    emit itemsChanged();
    startDownload(0, false);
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
    if (m_tasksModel) {
        m_tasksModel->notifyRowChanged(idx, {
            DownloadTaskListModel::StatusRole,
            DownloadTaskListModel::SpeedBpsRole
        });
    }
    scheduleSaveState(true);
    emit itemsChanged();
}

void DownloadManager::resume(const QString& id) {
    const int idx = indexById(id);
    if (idx < 0) return;
    if (m_tasks[idx].status == QStringLiteral("completed") || m_tasks[idx].status == QStringLiteral("downloading")) return;
    m_tasks[idx].error.clear();
    startDownload(idx, true);
}

void DownloadManager::cancelAndDelete(const QString& id) {
    const int idx = indexById(id);
    if (idx < 0) return;
    m_speedTrackers.remove(id);
    if (m_tasksModel) m_tasksModel->notifyRemoveStart(idx);
    const DownloadTask removed = m_tasks.takeAt(idx);
    if (m_tasksModel) m_tasksModel->notifyRemoveEnd();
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

void DownloadManager::startDownload(int idx, bool refreshMirrors) {
    if (idx < 0 || idx >= m_tasks.size()) return;
    auto& t = m_tasks[idx];
    if (m_proxy && (t.mirrors.isEmpty() || refreshMirrors)) {
        const QStringList freshMirrors = m_proxy->allMirrorRoots();
        if (!freshMirrors.isEmpty()) {
            t.mirrors = freshMirrors;
        }
    }
    t.status = QStringLiteral("downloading");
    t.error.clear();
    m_speedTrackers[t.id] = {t.downloadedBytes, QDateTime::currentMSecsSinceEpoch()};
    if (m_tasksModel) {
        m_tasksModel->notifyRowChanged(idx, {
            DownloadTaskListModel::StatusRole,
            DownloadTaskListModel::ErrorRole
        });
    }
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
    QList<DownloadTask> loaded;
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
        if (!t.id.isEmpty()) loaded.append(t);
    }
    if (!loaded.isEmpty()) {
        const int first = m_tasks.size();
        const int last = first + loaded.size() - 1;
        if (m_tasksModel) m_tasksModel->notifyInsertRange(first, last);
        m_tasks.append(loaded);
        if (m_tasksModel) m_tasksModel->notifyInsertEnd();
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
