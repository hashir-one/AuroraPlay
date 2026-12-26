#include "core/LocalFailoverProxy.hpp"

#include <QDateTime>
#include <QElapsedTimer>
#include <QFile>
#include <QFileInfo>
#include <QHostAddress>
#include <QMetaObject>
#include <QMimeDatabase>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QNetworkRequest>
#include <QPointer>
#include <QRegularExpression>
#include <QSet>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTimer>
#include <QUrlQuery>
#include <QUuid>
#include <algorithm>
#include <limits>
#include <memory>

namespace {
bool isSubtitleFileName(const QString& nameOrUrl) {
    const QString clean = nameOrUrl.section('?', 0, 0).trimmed().toLower();
    return clean.endsWith(QStringLiteral(".srt")) ||
           clean.endsWith(QStringLiteral(".vtt")) ||
           clean.endsWith(QStringLiteral(".ass")) ||
           clean.endsWith(QStringLiteral(".ssa"));
}

bool isIpLiteral(const QString& host) {
    QHostAddress addr;
    return addr.setAddress(host);
}

QString formatHostForDisplay(const QString& originRoot, bool shortLabel) {
    const QUrl u(originRoot);
    const QString host = u.host();
    if (host.isEmpty()) return originRoot;
    if (isIpLiteral(host) || host.compare(QStringLiteral("localhost"), Qt::CaseInsensitive) == 0) {
        return (u.port() > 0) ? QStringLiteral("%1:%2").arg(host).arg(u.port()) : host;
    }
    if (shortLabel) {
        return host.section(QLatin1Char('.'), 0, 0);
    }
    return host;
}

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
    QObject::connect(reply, &QNetworkReply::finished, reply, &QObject::deleteLater);
    if (reply->isRunning()) {
        reply->abort();
    }
    reply->deleteLater();
}

QStringList parseCommaOriginHeader(const QString& raw) {
    QStringList out;
    for (const QString& part : raw.split(QLatin1Char(','), Qt::SkipEmptyParts)) {
        const QString norm = LocalFailoverProxy::normalizeOriginRoot(part);
        if (!norm.isEmpty() && !out.contains(norm, Qt::CaseInsensitive)) {
            out.append(norm);
        }
    }
    return out;
}
} // namespace

class StreamTransferSession : public QObject {
    Q_OBJECT
public:
    StreamTransferSession(LocalFailoverProxy* owner,
                          QNetworkAccessManager* nam,
                          QTcpSocket* socket,
                          const QString& key,
                          const LocalFailoverProxy::StreamEntry& entry,
                          const QString& method,
                          qint64 startOff,
                          qint64 endOff,
                          bool hasEnd,
                          bool hasRange,
                          QObject* parent = nullptr)
        : QObject(parent),
          m_owner(owner),
          m_nam(nam),
          m_socket(socket),
          m_key(key),
          m_entry(entry),
          m_method(method),
          m_startOff(startOff),
          m_endOff(endOff),
          m_hasEnd(hasEnd),
          m_hasRange(hasRange) {
        m_stage1StallTimer.setSingleShot(true);
        connect(&m_stage1StallTimer, &QTimer::timeout, this, &StreamTransferSession::onStage1StallTimer);
        m_hedgeCheckTimer.setSingleShot(true);
        connect(&m_hedgeCheckTimer, &QTimer::timeout, this, &StreamTransferSession::onHedgeTimer);
        if (m_socket) {
            connect(m_socket, &QTcpSocket::disconnected, this, &StreamTransferSession::onClientDisconnected);
            connect(m_socket, &QTcpSocket::bytesWritten, this, &StreamTransferSession::onSocketBytesWritten);
        }
    }

    ~StreamTransferSession() override {
        cleanupInternal(false);
    }

    void start() {
        if (!m_owner || !m_nam || !m_socket || m_socket->state() != QAbstractSocket::ConnectedState) {
            finishAndClose();
            return;
        }

        m_totalSize = m_owner->knownTotalSize(m_key);
        if (m_totalSize > 0 && m_startOff >= m_totalSize) {
            send416(m_totalSize);
            return;
        }

        const bool isSub = isSubtitleFileName(m_entry.fileName) || isSubtitleFileName(m_entry.originalUrl);
        const qint64 reqLen = (m_hasEnd && m_endOff >= m_startOff) ? (m_endOff - m_startOff + 1) : -1;
        m_boundedSmall = (m_method == QStringLiteral("HEAD")) || isSub || (reqLen > 0 && reqLen <= LocalFailoverProxy::kProbeMaxBytes);

        if (m_method == QStringLiteral("HEAD")) {
            launchHeadProbe();
            return;
        }

        // Check 32 MiB (streamKey, chunkStart) LRU RAM cache first
        LocalFailoverProxy::PrefetchSlot ramHit;
        if (m_owner->takePrefetchWindow(m_key, m_startOff, &ramHit) && !ramHit.data.isEmpty()) {
            if (ramHit.totalSize > 0) {
                m_totalSize = ramHit.totalSize;
                m_owner->setKnownTotalSize(m_key, m_totalSize);
                if (m_startOff >= m_totalSize) {
                    send416(m_totalSize);
                    return;
                }
            }
            if (!ramHit.contentType.isEmpty()) {
                m_contentType = ramHit.contentType;
            }
            const qint64 relOff = m_startOff - ramHit.startOffset;
            const qint64 availInRam = ramHit.data.size() - relOff;
            qint64 ramSendLen = availInRam;
            if (m_hasEnd && m_endOff >= m_startOff) {
                ramSendLen = qMin(availInRam, m_endOff - m_startOff + 1);
            }
            const QByteArray ramSlice = ramHit.data.mid(static_cast<int>(relOff), static_cast<int>(ramSendLen));
            const qint64 ramServedEnd = m_startOff + ramSlice.size() - 1;

            if (m_totalSize > 0) {
                m_targetEnd = (m_hasEnd && m_endOff >= m_startOff)
                                  ? qMin(m_endOff, m_totalSize - 1)
                                  : (m_totalSize - 1);
            } else if (m_hasEnd && m_endOff >= m_startOff) {
                m_targetEnd = m_endOff;
            }

            const bool satisfiesBoundedEnd = m_hasEnd && m_endOff >= m_startOff && (ramServedEnd >= m_endOff);
            const bool reachesKnownEof = m_totalSize > 0 && (ramServedEnd + 1 >= m_totalSize);
            const bool completelyInRam = satisfiesBoundedEnd || reachesKnownEof;

            sendClientHeaders();
            m_socket->write(ramSlice);
            m_nextExpectedByte = m_startOff + ramSlice.size();

            if (completelyInRam) {
                finishAndClose();
                return;
            }
            if (m_totalSize > 0 || (m_hasEnd && m_endOff >= m_startOff)) {
                m_pipelineStarted = true;
                pumpOrderedChunks();
                scheduleLookahead();
                return;
            }
            // Fall through to Stage 1 from m_nextExpectedByte if totalSize still unknown
            launchStage1Probe(m_nextExpectedByte);
            return;
        }

        if (m_boundedSmall || m_totalSize <= 0) {
            launchStage1Probe(m_startOff);
            return;
        }

        // Known totalSize and large/open-ended request: jump straight into 2 MiB chunk pipeline!
        m_targetEnd = (m_hasEnd && m_endOff >= m_startOff)
                          ? qMin(m_endOff, m_totalSize - 1)
                          : (m_totalSize - 1);
        sendClientHeaders();
        m_nextExpectedByte = m_startOff;
        m_pipelineStarted = true;
        pumpOrderedChunks();
        scheduleLookahead();
    }

    void abortAndClose() {
        cleanupInternal(true);
        emit sessionFinished(this);
    }

signals:
    void sessionFinished(StreamTransferSession* self);

private slots:
    void onClientDisconnected() {
        cleanupInternal(false);
        emit sessionFinished(this);
    }

    void onSocketBytesWritten(qint64) {
        if (m_aborted || !m_pipelineStarted) return;
        pumpOrderedChunks();
        scheduleLookahead();
    }

    void onStage1StallTimer() {
        if (m_aborted || !m_owner || !m_stage1Reply || m_stage1Forwarded > 0) return;
        QNetworkReply* stalled = m_stage1Reply.data();
        m_stage1Reply.clear();
        m_owner->releaseInflight(m_stage1Origin);
        disconnectAndAbortReply(stalled, this);
        m_owner->recordMirrorOutcome(m_stage1Origin, false, LocalFailoverProxy::kHedgeDelayMs);
        m_stage1FailedOrigins.insert(m_stage1Origin);
        if (++m_stage1Retries < 6) {
            launchStage1Probe(m_stage1Start);
            return;
        }
        send502AndClose();
    }

    void onHedgeTimer() {
        if (m_aborted || !m_owner || !m_nam) return;
        auto it = m_chunks.find(m_nextExpectedByte);
        if (it == m_chunks.end()) return;
        ChunkFetch* c = it.value().get();
        if (!c || c->completed || c->hedged || c->gotPayloadBytes) return;

        QSet<QString> excl = c->failedOrigins;
        if (!c->primaryOrigin.isEmpty()) excl.insert(c->primaryOrigin);

        int healthyTier1 = 0;
        const QString altOrigin = m_owner->selectNodeForChunk(m_entry, excl, true, &healthyTier1);
        if (altOrigin.isEmpty() || altOrigin == c->primaryOrigin) return;

        c->hedged = true;
        c->hedgeOrigin = altOrigin;
        launchChunkReply(it.value(), false);
    }

private:
    struct ChunkFetch {
        qint64 start = 0;
        qint64 end = 0;
        qint64 expectedLen = 0;
        bool completed = false;
        bool gotPayloadBytes = false;
        bool hedged = false;
        bool soloTier1 = false;
        int retries = 0;
        qint64 dispatchedMs = 0;
        QString primaryOrigin;
        QString hedgeOrigin;
        QString winningOrigin;
        QSet<QString> failedOrigins;
        QPointer<QNetworkReply> primaryReply;
        QPointer<QNetworkReply> hedgeReply;
        QByteArray primaryBuf;
        QByteArray hedgeBuf;
        QByteArray finalData;
        QElapsedTimer primaryClock;
        QElapsedTimer hedgeClock;
        bool primaryMetaOk = false;
        bool hedgeMetaOk = false;
        bool primaryInflightHeld = false;
        bool hedgeInflightHeld = false;
    };

    void send416(qint64 totalSize) {
        if (m_socket && m_socket->state() == QAbstractSocket::ConnectedState) {
            QByteArray hdr = "HTTP/1.1 416 Range Not Satisfiable\r\nContent-Range: bytes */";
            hdr += (totalSize > 0) ? QByteArray::number(totalSize) : QByteArray("*");
            hdr += "\r\nConnection: close\r\n\r\n";
            m_socket->write(hdr);
            m_socket->disconnectFromHost();
        }
        cleanupInternal(false);
        emit sessionFinished(this);
    }

    void send502AndClose() {
        if (!m_headersSent && m_socket && m_socket->state() == QAbstractSocket::ConnectedState) {
            m_headersSent = true;
            m_socket->write("HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n");
            m_socket->disconnectFromHost();
        } else if (m_socket && m_socket->state() == QAbstractSocket::ConnectedState) {
            m_socket->disconnectFromHost();
        }
        cleanupInternal(false);
        emit sessionFinished(this);
    }

    void finishAndClose() {
        if (m_socket && m_socket->state() == QAbstractSocket::ConnectedState) {
            m_socket->disconnectFromHost();
        }
        cleanupInternal(false);
        emit sessionFinished(this);
    }

    void sendClientHeaders() {
        if (m_headersSent || !m_socket || m_socket->state() != QAbstractSocket::ConnectedState) return;
        m_headersSent = true;

        const bool send206 = m_hasRange || m_startOff > 0;
        qint64 effectiveEnd = m_targetEnd;
        if (effectiveEnd < 0 && m_totalSize > 0) {
            effectiveEnd = (m_hasEnd && m_endOff >= m_startOff) ? qMin(m_endOff, m_totalSize - 1) : (m_totalSize - 1);
        }
        qint64 respLen = -1;
        if (effectiveEnd >= m_startOff) {
            respLen = effectiveEnd - m_startOff + 1;
        }

        QByteArray hdr;
        hdr += send206 ? "HTTP/1.1 206 Partial Content\r\n" : "HTTP/1.1 200 OK\r\n";
        hdr += "Accept-Ranges: bytes\r\n";
        hdr += "Content-Type: " + (m_contentType.isEmpty() ? QByteArray("application/octet-stream") : m_contentType.toUtf8()) + "\r\n";
        if (send206 && effectiveEnd >= m_startOff) {
            const QByteArray totalStr = (m_totalSize > 0) ? QByteArray::number(m_totalSize) : QByteArray("*");
            hdr += QStringLiteral("Content-Range: bytes %1-%2/%3\r\n")
                       .arg(m_startOff)
                       .arg(effectiveEnd)
                       .arg(QString::fromLatin1(totalStr))
                       .toUtf8();
        }
        if (respLen >= 0) {
            hdr += "Content-Length: " + QByteArray::number(respLen) + "\r\n";
        }
        hdr += "Connection: close\r\n\r\n";
        m_socket->write(hdr);
    }

    void ingestHeadersFromReply(QNetworkReply* reply) {
        if (!reply || !m_owner) return;
        const QString t1 = reply->hasRawHeader("X-Aurora-Tier1-Mirrors")
                               ? QString::fromUtf8(reply->rawHeader("X-Aurora-Tier1-Mirrors"))
                               : QString();
        const QString over = reply->hasRawHeader("X-Aurora-Overflow-Mirrors")
                                 ? QString::fromUtf8(reply->rawHeader("X-Aurora-Overflow-Mirrors"))
                                 : QString();
        const QString all = reply->hasRawHeader("X-Aurora-Mirrors")
                                ? QString::fromUtf8(reply->rawHeader("X-Aurora-Mirrors"))
                                : QString();
        if (!t1.isEmpty() || !over.isEmpty() || !all.isEmpty()) {
            m_owner->ingestStreamMirrorHeaders(t1, over, all);
        }
        if (reply->hasRawHeader("Content-Type")) {
            const QString ct = QString::fromUtf8(reply->rawHeader("Content-Type")).trimmed();
            if (!ct.isEmpty()) m_contentType = ct;
        }
    }

    QNetworkRequest buildUpstreamRequest(const QString& originRoot, qint64 rangeStart, qint64 rangeEnd, bool openEnded) const {
        const bool isPersonal = !m_entry.personalOrigin.isEmpty() &&
                                originRoot.compare(m_entry.personalOrigin, Qt::CaseInsensitive) == 0;
        const bool isCoord = !isPersonal && m_owner->isCoordinatorOrigin(originRoot, m_entry);
        const QString url = isPersonal
                                ? m_entry.personalStreamUrl
                                : (originRoot.isEmpty()
                                       ? m_entry.originalUrl
                                       : LocalFailoverProxy::rewriteUrlToOrigin(m_entry.originalUrl, originRoot, isCoord));
        QNetworkRequest req{QUrl(url)};
        req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
        req.setHeader(QNetworkRequest::UserAgentHeader,
                      QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));
        if (rangeStart >= 0) {
            const QString rVal = (!openEnded && rangeEnd >= rangeStart)
                                     ? QStringLiteral("bytes=%1-%2").arg(rangeStart).arg(rangeEnd)
                                     : QStringLiteral("bytes=%1-").arg(rangeStart);
            req.setRawHeader("Range", rVal.toUtf8());
        }
        return req;
    }

    void launchHeadProbe() {
        const QString origin = m_owner->selectNodeForChunk(m_entry, m_stage1FailedOrigins, false);
        if (origin.isEmpty()) {
            send502AndClose();
            return;
        }
        QNetworkRequest req = buildUpstreamRequest(origin, m_hasRange ? m_startOff : -1, m_endOff, !m_hasEnd);
        QNetworkReply* reply = m_nam->head(req);
        m_stage1Reply = reply;
        m_stage1Origin = origin;
        m_stage1Clock.start();
        m_owner->acquireInflight(origin);

        connect(reply, &QNetworkReply::finished, this, [this, reply, origin]() {
            if (m_stage1Reply == reply) {
                m_stage1Reply.clear();
                m_stage1StallTimer.stop();
            }
            m_owner->releaseInflight(origin);
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const qint64 elapsed = qMax<qint64>(1, m_stage1Clock.elapsed());
            const QNetworkReply::NetworkError netErr = reply->error();
            QByteArray cr416;
            if (code == 416 && reply->hasRawHeader("Content-Range")) {
                cr416 = reply->rawHeader("Content-Range");
            }
            if (code > 0 && code < 400) {
                ingestHeadersFromReply(reply);
                if (code == 206 && reply->hasRawHeader("Content-Range")) {
                    qint64 s = 0, e = -1, tot = -1;
                    LocalFailoverProxy::parseContentRange(QString::fromUtf8(reply->rawHeader("Content-Range")), &s, &e, &tot);
                    if (tot > 0) {
                        m_totalSize = tot;
                        m_owner->setKnownTotalSize(m_key, tot);
                    }
                } else if (code == 200) {
                    const QVariant cl = reply->header(QNetworkRequest::ContentLengthHeader);
                    if (cl.isValid() && cl.toLongLong() > 0 && m_startOff == 0) {
                        m_totalSize = cl.toLongLong();
                        m_owner->setKnownTotalSize(m_key, m_totalSize);
                    }
                }
            }
            reply->deleteLater();
            if (m_aborted) return;

            if (code == 416) {
                qint64 tot = m_totalSize;
                if (tot <= 0 && !cr416.isEmpty()) {
                    qint64 s = 0, e = -1;
                    LocalFailoverProxy::parseContentRange(QString::fromUtf8(cr416), &s, &e, &tot);
                }
                send416(tot);
                return;
            }
            if (code >= 400 || code == 0 || netErr != QNetworkReply::NoError) {
                m_owner->recordMirrorOutcome(origin, false, elapsed);
                m_stage1FailedOrigins.insert(origin);
                if (++m_stage1Retries < 6) {
                    launchHeadProbe();
                    return;
                }
                send502AndClose();
                return;
            }
            m_owner->recordMirrorOutcome(origin, true, elapsed);
            sendClientHeaders();
            finishAndClose();
        });
    }

    void launchStage1Probe(qint64 probeStart) {
        if (m_aborted || !m_owner || !m_nam) return;
        const QString origin = m_owner->selectNodeForChunk(m_entry, m_stage1FailedOrigins, false);
        if (origin.isEmpty()) {
            send502AndClose();
            return;
        }
        m_stage1Origin = origin;
        m_stage1Start = probeStart;
        m_stage1Forwarded = 0;
        m_stage1SpeedBytes = 0;
        m_stage1OutcomeRecorded = false;
        m_stage1CacheBuf.clear();

        const bool openSub = isSubtitleFileName(m_entry.fileName) && !m_hasEnd;
        if (m_boundedSmall && !openSub && m_hasEnd && m_endOff >= probeStart) {
            m_stage1ReqEnd = m_endOff;
        } else if (!m_boundedSmall) {
            m_stage1ReqEnd = probeStart + LocalFailoverProxy::kProbeMaxBytes - 1;
        } else {
            m_stage1ReqEnd = -1;
        }
        if (m_totalSize > 0 && m_stage1ReqEnd >= m_totalSize) {
            m_stage1ReqEnd = m_totalSize - 1;
        }

        QNetworkRequest req = buildUpstreamRequest(origin, probeStart, m_stage1ReqEnd, m_stage1ReqEnd < 0);
        QNetworkReply* reply = m_nam->get(req);
        reply->setReadBufferSize(2 * 1024 * 1024);
        m_stage1Reply = reply;
        m_stage1Clock.start();
        m_stage1SpeedClock.start();
        const int stallMs = (!m_entry.personalOrigin.isEmpty() &&
                             origin.compare(m_entry.personalOrigin, Qt::CaseInsensitive) == 0)
                                ? 3000
                                : LocalFailoverProxy::kHedgeDelayMs;
        m_stage1StallTimer.start(stallMs);
        m_owner->acquireInflight(origin);

        connect(reply, &QNetworkReply::metaDataChanged, this, [this, reply, origin]() {
            if (m_aborted || m_stage1Reply != reply) return;
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code == 416) {
                if (!m_headersSent && reply->hasRawHeader("Content-Range")) {
                    qint64 s = 0, e = -1, tot = -1;
                    LocalFailoverProxy::parseContentRange(QString::fromUtf8(reply->rawHeader("Content-Range")), &s, &e, &tot);
                    if (tot > 0) {
                        m_totalSize = tot;
                        m_owner->setKnownTotalSize(m_key, tot);
                    }
                }
                return;
            }
            if (code >= 400 || code == 0) return;

            if (!m_stage1OutcomeRecorded) {
                m_stage1OutcomeRecorded = true;
                m_owner->recordMirrorOutcome(origin, true, m_stage1Clock.elapsed());
            }
            ingestHeadersFromReply(reply);

            if (code == 206 && reply->hasRawHeader("Content-Range")) {
                qint64 s = 0, e = -1, tot = -1;
                LocalFailoverProxy::parseContentRange(QString::fromUtf8(reply->rawHeader("Content-Range")), &s, &e, &tot);
                if (tot > 0) {
                    m_totalSize = tot;
                    m_owner->setKnownTotalSize(m_key, tot);
                }
                if (e >= s && (m_stage1ReqEnd < 0 || e < m_stage1ReqEnd)) {
                    m_stage1ReqEnd = e;
                }
            } else if (code == 200) {
                const QVariant cl = reply->header(QNetworkRequest::ContentLengthHeader);
                if (cl.isValid() && cl.toLongLong() > 0 && m_stage1Start == 0) {
                    m_totalSize = cl.toLongLong();
                    m_owner->setKnownTotalSize(m_key, m_totalSize);
                    if (m_stage1ReqEnd >= m_totalSize) {
                        m_stage1ReqEnd = m_totalSize - 1;
                    }
                } else if (m_totalSize <= 0 && !m_boundedSmall) {
                    // Server returned 200 OK without Content-Length (no Range support): stream to EOF.
                    m_stage1ReqEnd = -1;
                }
            }

            if (m_totalSize > 0) {
                m_targetEnd = (m_hasEnd && m_endOff >= m_startOff)
                                  ? qMin(m_endOff, m_totalSize - 1)
                                  : (m_totalSize - 1);
            } else if (m_hasEnd && m_endOff >= m_startOff) {
                m_targetEnd = m_endOff;
            }

            if (!m_headersSent) {
                sendClientHeaders();
            }

            // If we just learned totalSize for an open-ended/large stream, pre-launch 2 MiB lookahead chunks right away!
            if (!m_boundedSmall && m_totalSize > 0 && m_stage1ReqEnd >= 0 && !m_pipelineStarted) {
                const qint64 nextAfterProbe = m_stage1ReqEnd + 1;
                if (nextAfterProbe <= m_targetEnd) {
                    m_nextExpectedByte = m_stage1Start + m_stage1Forwarded;
                    m_pipelineStarted = true;
                    // Lookahead starts at nextAfterProbe while Stage 1 finishes streaming [stage1Start..stage1ReqEnd]
                    scheduleLookaheadFrom(nextAfterProbe);
                }
            }
        });

        connect(reply, &QNetworkReply::readyRead, this, [this, reply, origin]() {
            if (m_aborted || m_stage1Reply != reply) return;
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code >= 400) {
                (void)safeReplyReadAll(reply);
                return;
            }
            const QByteArray chunk = safeReplyReadAll(reply);
            if (chunk.isEmpty()) return;
            m_stage1StallTimer.stop();

            if (!m_headersSent) {
                sendClientHeaders();
            }

            QByteArray toWrite = chunk;
            if (m_stage1ReqEnd >= 0) {
                const qint64 maxAllowed = (m_stage1ReqEnd - m_stage1Start + 1) - m_stage1Forwarded;
                if (maxAllowed <= 0) {
                    // Server sent more than our bounded probe (e.g. ignored Range and returned 200 OK): cap cleanly!
                    m_stage1CappedAtProbe = true;
                    disconnectAndAbortReply(reply, this);
                    m_stage1Reply.clear();
                    m_owner->releaseInflight(origin);
                    completeStage1AfterCap();
                    return;
                }
                if (toWrite.size() > maxAllowed) {
                    toWrite = toWrite.left(static_cast<int>(maxAllowed));
                    m_stage1CappedAtProbe = true;
                }
            }

            if (m_socket && m_socket->state() == QAbstractSocket::ConnectedState && !toWrite.isEmpty()) {
                m_socket->write(toWrite);
            }
            m_stage1Forwarded += toWrite.size();
            m_stage1SpeedBytes += toWrite.size();
            if (m_stage1CacheBuf.size() + toWrite.size() <= LocalFailoverProxy::kChunkBytes) {
                m_stage1CacheBuf.append(toWrite);
            }
            if (m_stage1SpeedBytes > 0 && m_stage1SpeedClock.elapsed() >= 900) {
                m_owner->recordTelemetry(origin, m_stage1SpeedBytes, m_stage1SpeedClock.elapsed());
                m_stage1SpeedBytes = 0;
                m_stage1SpeedClock.restart();
            }
            if (m_stage1CappedAtProbe) {
                disconnectAndAbortReply(reply, this);
                m_stage1Reply.clear();
                m_owner->releaseInflight(origin);
                completeStage1AfterCap();
            }
        });

        connect(reply, &QNetworkReply::finished, this, [this, reply, origin]() {
            if (m_stage1Reply == reply) {
                m_stage1Reply.clear();
                m_stage1StallTimer.stop();
            }
            m_owner->releaseInflight(origin);
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const QNetworkReply::NetworkError netErr = reply->error();
            const qint64 elapsed = qMax<qint64>(1, m_stage1Clock.elapsed());

            if (!m_aborted && code > 0 && code < 400) {
                const QByteArray tail = safeReplyReadAll(reply);
                if (!tail.isEmpty()) {
                    if (!m_headersSent) sendClientHeaders();
                    QByteArray toWrite = tail;
                    if (m_stage1ReqEnd >= 0) {
                        const qint64 maxAllowed = (m_stage1ReqEnd - m_stage1Start + 1) - m_stage1Forwarded;
                        if (maxAllowed <= 0) toWrite.clear();
                        else if (toWrite.size() > maxAllowed) toWrite = toWrite.left(static_cast<int>(maxAllowed));
                    }
                    if (!toWrite.isEmpty() && m_socket && m_socket->state() == QAbstractSocket::ConnectedState) {
                        m_socket->write(toWrite);
                        m_stage1Forwarded += toWrite.size();
                        m_stage1SpeedBytes += toWrite.size();
                        if (m_stage1CacheBuf.size() + toWrite.size() <= LocalFailoverProxy::kChunkBytes) {
                            m_stage1CacheBuf.append(toWrite);
                        }
                    }
                }
            }
            QByteArray cr416;
            if (code == 416 && reply->hasRawHeader("Content-Range")) {
                cr416 = reply->rawHeader("Content-Range");
            }
            reply->deleteLater();
            if (m_aborted || !m_socket || m_socket->state() != QAbstractSocket::ConnectedState) return;

            if (code == 416 && !m_headersSent) {
                qint64 tot = m_totalSize;
                if (tot <= 0 && !cr416.isEmpty()) {
                    qint64 s = 0, e = -1;
                    LocalFailoverProxy::parseContentRange(QString::fromUtf8(cr416), &s, &e, &tot);
                }
                send416(tot);
                return;
            }

            if (m_stage1SpeedBytes > 0 && code < 400 && netErr == QNetworkReply::NoError) {
                m_owner->recordTelemetry(origin, m_stage1SpeedBytes, qMax<qint64>(1, m_stage1SpeedClock.elapsed()));
            }

            const qint64 expectedSliceEnd = (m_stage1ReqEnd >= 0)
                                                ? ((m_totalSize > 0) ? qMin(m_stage1ReqEnd, m_totalSize - 1) : m_stage1ReqEnd)
                                                : -1;
            const bool truncatedSlice = (expectedSliceEnd >= m_stage1Start) &&
                                        (m_stage1Start + m_stage1Forwarded <= expectedSliceEnd);
            const bool badStatus = (code == 0 || code >= 400 || netErr != QNetworkReply::NoError || truncatedSlice);

            if (!badStatus && !m_stage1CacheBuf.isEmpty()) {
                m_owner->storePrefetchWindow(m_key, m_stage1Start, m_totalSize, m_contentType, m_stage1CacheBuf);
            }

            m_nextExpectedByte = m_stage1Start + m_stage1Forwarded;

            if (badStatus) {
                m_owner->recordMirrorOutcome(origin, false, elapsed);
                m_stage1FailedOrigins.insert(origin);
                if (m_headersSent && m_totalSize > 0 && m_nextExpectedByte < m_totalSize && !m_boundedSmall) {
                    // Headers already sent with known totalSize: seamlessly finish remaining bytes via chunk pipeline!
                    m_pipelineStarted = true;
                    pumpOrderedChunks();
                    scheduleLookahead();
                    return;
                }
                if (++m_stage1Retries < 6) {
                    launchStage1Probe(m_nextExpectedByte);
                    return;
                }
                if (m_headersSent && m_totalSize > 0 && m_nextExpectedByte < m_totalSize) {
                    // Try pipeline even after stage1 retries if totalSize known
                    m_pipelineStarted = true;
                    pumpOrderedChunks();
                    scheduleLookahead();
                    return;
                }
                send502AndClose();
                return;
            }

            completeStage1AfterCap();
        });
    }

    void completeStage1AfterCap() {
        if (m_aborted) return;
        m_nextExpectedByte = m_stage1Start + m_stage1Forwarded;
        if (!m_stage1CacheBuf.isEmpty()) {
            m_owner->storePrefetchWindow(m_key, m_stage1Start, m_totalSize, m_contentType, m_stage1CacheBuf);
        }
        const bool reachedTargetEnd = (m_targetEnd >= 0 && m_nextExpectedByte > m_targetEnd);
        const bool reachedTotalEof = (m_totalSize > 0 && m_nextExpectedByte >= m_totalSize);
        if (m_boundedSmall || reachedTargetEnd || reachedTotalEof) {
            finishAndClose();
            return;
        }
        if (m_totalSize <= 0 && m_stage1Forwarded == 0) {
            send502AndClose();
            return;
        }
        m_pipelineStarted = true;
        pumpOrderedChunks();
        scheduleLookahead();
    }

    int activeChunkFetchCount() const {
        int c = 0;
        for (auto it = m_chunks.constBegin(); it != m_chunks.constEnd(); ++it) {
            if (it.value() && !it.value()->completed) ++c;
        }
        return c;
    }

    void scheduleLookahead() {
        const qint64 minCursor = (!m_stage1Reply.isNull() && m_stage1ReqEnd >= 0)
                                     ? qMax(m_nextExpectedByte, m_stage1ReqEnd + 1)
                                     : m_nextExpectedByte;
        scheduleLookaheadFrom(minCursor);
    }

    void scheduleLookaheadFrom(qint64 startCursor) {
        if (m_aborted || !m_owner || !m_nam || !m_socket || m_socket->state() != QAbstractSocket::ConnectedState) {
            return;
        }
        if (m_socket->bytesToWrite() >= LocalFailoverProxy::kBackpressureBytes) {
            return;
        }

        qint64 cursor = qMax(m_nextExpectedByte, startCursor);
        const qint64 limitEnd = (m_targetEnd >= 0) ? m_targetEnd : ((m_totalSize > 0) ? m_totalSize - 1 : -1);

        while (m_socket->bytesToWrite() < LocalFailoverProxy::kBackpressureBytes &&
               activeChunkFetchCount() < LocalFailoverProxy::kPrefetchAheadChunks) {
            if (limitEnd >= 0 && cursor > limitEnd) break;

            // Skip past chunks already in-flight/completed in m_chunks
            bool skipped = false;
            for (auto it = m_chunks.constBegin(); it != m_chunks.constEnd(); ++it) {
                const auto& cf = it.value();
                if (cf && cursor >= cf->start && cursor <= cf->end) {
                    cursor = cf->end + 1;
                    skipped = true;
                    break;
                }
            }
            if (skipped) continue;

            // Skip past chunks already warm in 32 MiB RAM LRU cache
            LocalFailoverProxy::PrefetchSlot ramHit;
            if (m_owner->takePrefetchWindow(m_key, cursor, &ramHit) && !ramHit.data.isEmpty()) {
                const qint64 ramEnd = ramHit.startOffset + ramHit.data.size() - 1;
                if (ramEnd >= cursor) {
                    cursor = ramEnd + 1;
                    continue;
                }
            }

            const qint64 alignedEnd = ((cursor / LocalFailoverProxy::kChunkBytes) + 1) * LocalFailoverProxy::kChunkBytes - 1;
            const qint64 chunkEnd = (limitEnd >= 0) ? qMin(limitEnd, alignedEnd) : alignedEnd;
            if (chunkEnd < cursor) break;

            auto cf = std::make_shared<ChunkFetch>();
            cf->start = cursor;
            cf->end = chunkEnd;
            cf->expectedLen = chunkEnd - cursor + 1;
            if (cursor == m_nextExpectedByte && !m_stage1FailedOrigins.isEmpty()) {
                cf->failedOrigins = m_stage1FailedOrigins;
            }
            m_chunks.insert(cursor, cf);
            launchChunkReply(cf, true);
            cursor = chunkEnd + 1;
        }
        armHedgeTimerForLeadChunk();
    }

    void armHedgeTimerForLeadChunk() {
        if (m_aborted) return;
        auto it = m_chunks.find(m_nextExpectedByte);
        if (it == m_chunks.end()) {
            m_hedgeCheckTimer.stop();
            return;
        }
        const auto& c = it.value();
        if (!c || c->completed || c->hedged || c->gotPayloadBytes) {
            m_hedgeCheckTimer.stop();
            return;
        }
        const int deadline = c->soloTier1 ? LocalFailoverProxy::kSoloTier1HedgeDelayMs
                                          : LocalFailoverProxy::kHedgeDelayMs;
        const qint64 elapsed = QDateTime::currentMSecsSinceEpoch() - c->dispatchedMs;
        const int rem = qMax(10, deadline - static_cast<int>(elapsed));
        m_hedgeCheckTimer.start(rem);
    }

    void launchChunkReply(const std::shared_ptr<ChunkFetch>& cf, bool isPrimary) {
        if (m_aborted || !m_owner || !m_nam || !cf) return;

        int healthyTier1 = 0;
        QSet<QString> excl = cf->failedOrigins;
        if (!isPrimary && !cf->primaryOrigin.isEmpty()) {
            excl.insert(cf->primaryOrigin);
        }
        const QString origin = m_owner->selectNodeForChunk(m_entry, excl, !isPrimary, &healthyTier1);
        if (origin.isEmpty()) {
            if (isPrimary) {
                send502AndClose();
            }
            return;
        }

        if (isPrimary) {
            cf->primaryOrigin = origin;
            cf->soloTier1 = (healthyTier1 <= 1);
            cf->dispatchedMs = QDateTime::currentMSecsSinceEpoch();
            cf->primaryBuf.clear();
            cf->primaryMetaOk = false;
            cf->primaryClock.restart();
            cf->primaryInflightHeld = true;
        } else {
            cf->hedgeOrigin = origin;
            cf->hedgeBuf.clear();
            cf->hedgeMetaOk = false;
            cf->hedgeClock.restart();
            cf->hedgeInflightHeld = true;
        }
        m_owner->acquireInflight(origin);

        QNetworkRequest req = buildUpstreamRequest(origin, cf->start, cf->end, false);
        QNetworkReply* reply = m_nam->get(req);
        reply->setReadBufferSize(2 * 1024 * 1024);
        if (isPrimary) {
            cf->primaryReply = reply;
        } else {
            cf->hedgeReply = reply;
        }

        connect(reply, &QNetworkReply::metaDataChanged, this, [this, cf, reply, isPrimary, origin]() {
            if (m_aborted) return;
            if ((isPrimary && cf->primaryReply != reply) || (!isPrimary && cf->hedgeReply != reply)) return;
            if (cf->completed) return;

            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code >= 400 || code == 0) return;

            // If upstream returned 200 OK for a mid-file chunk (start > 0), it ignored Range! Abort & fail over!
            if (code == 200 && cf->start > 0) {
                releaseReply(cf, isPrimary, true);
                m_owner->recordMirrorOutcome(origin, false, 0);
                cf->failedOrigins.insert(origin);
                if (isPrimary && !cf->hedgeReply) {
                    retryPrimaryChunk(cf);
                }
                return;
            }

            ingestHeadersFromReply(reply);
            if (isPrimary) {
                cf->primaryMetaOk = true;
            } else {
                cf->hedgeMetaOk = true;
            }
        });

        connect(reply, &QNetworkReply::readyRead, this, [this, cf, reply, isPrimary, origin]() {
            if (m_aborted || cf->completed) {
                (void)safeReplyReadAll(reply);
                return;
            }
            if ((isPrimary && cf->primaryReply != reply) || (!isPrimary && cf->hedgeReply != reply)) {
                (void)safeReplyReadAll(reply);
                return;
            }
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code >= 400 || code == 0) {
                (void)safeReplyReadAll(reply);
                return;
            }
            const QByteArray data = safeReplyReadAll(reply);
            if (data.isEmpty()) return;

            if (isPrimary) {
                cf->primaryBuf.append(data);
            } else {
                cf->hedgeBuf.append(data);
            }

            if (!cf->gotPayloadBytes) {
                cf->gotPayloadBytes = true;
                cf->winningOrigin = origin;
                if (cf->start == m_nextExpectedByte) {
                    m_hedgeCheckTimer.stop();
                }
                // Cancel the losing racer cleanly!
                if (isPrimary && cf->hedgeReply) {
                    const QString loser = cf->hedgeOrigin;
                    releaseReply(cf, false, true);
                    m_owner->recordHedgeLoss(loser);
                } else if (!isPrimary && cf->primaryReply) {
                    const QString loser = cf->primaryOrigin;
                    releaseReply(cf, true, true);
                    m_owner->recordHedgeLoss(loser);
                }
            }
        });

        connect(reply, &QNetworkReply::finished, this, [this, cf, reply, isPrimary, origin]() {
            const bool isCurrent = isPrimary ? (cf->primaryReply == reply) : (cf->hedgeReply == reply);
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const QNetworkReply::NetworkError netErr = reply->error();
            const qint64 elapsedMs = qMax<qint64>(1, isPrimary ? cf->primaryClock.elapsed() : cf->hedgeClock.elapsed());

            if (!m_aborted && !cf->completed && isCurrent && code > 0 && code < 400 && netErr == QNetworkReply::NoError) {
                const QByteArray tail = safeReplyReadAll(reply);
                if (!tail.isEmpty()) {
                    if (isPrimary) cf->primaryBuf.append(tail);
                    else cf->hedgeBuf.append(tail);
                }
            }
            releaseReply(cf, isPrimary, false);
            if (m_aborted || cf->completed || !isCurrent) return;

            QByteArray& buf = isPrimary ? cf->primaryBuf : cf->hedgeBuf;
            if (buf.size() > cf->expectedLen) {
                buf.truncate(static_cast<int>(cf->expectedLen));
            }
            const bool validSize = (buf.size() == cf->expectedLen) ||
                                   (m_totalSize > 0 && cf->end == m_totalSize - 1 && !buf.isEmpty());
            const bool ok = (code == 206 || code == 200) && netErr == QNetworkReply::NoError && validSize;

            if (!ok) {
                m_owner->recordMirrorOutcome(origin, false, elapsedMs);
                cf->failedOrigins.insert(origin);
                buf.clear();
                const bool otherRunning = isPrimary ? !cf->hedgeReply.isNull() : !cf->primaryReply.isNull();
                if (otherRunning) {
                    return; // Let the other hedged racer finish
                }
                if (isPrimary || !cf->primaryReply) {
                    retryPrimaryChunk(cf);
                }
                return;
            }

            // Winner completed! Cancel any still-running loser
            if (isPrimary && cf->hedgeReply) {
                const QString loser = cf->hedgeOrigin;
                releaseReply(cf, false, true);
                m_owner->recordHedgeLoss(loser);
            } else if (!isPrimary && cf->primaryReply) {
                const QString loser = cf->primaryOrigin;
                releaseReply(cf, true, true);
                m_owner->recordHedgeLoss(loser);
            }

            cf->completed = true;
            cf->winningOrigin = origin;
            cf->finalData = std::move(buf);
            if (cf->start == m_nextExpectedByte) {
                m_hedgeCheckTimer.stop();
            }

            m_owner->recordMirrorOutcome(origin, true, elapsedMs);
            m_owner->recordTelemetry(origin, cf->finalData.size(), elapsedMs);
            m_owner->storePrefetchWindow(m_key, cf->start, m_totalSize, m_contentType, cf->finalData);

            pumpOrderedChunks();
            scheduleLookahead();
        });
    }

    void retryPrimaryChunk(const std::shared_ptr<ChunkFetch>& cf) {
        if (m_aborted || !cf || cf->completed) return;
        if (++cf->retries > 6) {
            send502AndClose();
            return;
        }
        if (cf->failedOrigins.size() >= qMax(1, m_owner->allMirrorRoots().size())) {
            // Allow retrying cooled-down nodes after exhausting distinct mirrors once
            cf->failedOrigins.clear();
        }
        launchChunkReply(cf, true);
        armHedgeTimerForLeadChunk();
    }

    void releaseReply(const std::shared_ptr<ChunkFetch>& cf, bool isPrimary, bool abortNow) {
        if (!cf) return;
        QPointer<QNetworkReply>& ref = isPrimary ? cf->primaryReply : cf->hedgeReply;
        bool& held = isPrimary ? cf->primaryInflightHeld : cf->hedgeInflightHeld;
        const QString& origin = isPrimary ? cf->primaryOrigin : cf->hedgeOrigin;
        if (held && m_owner) {
            held = false;
            m_owner->releaseInflight(origin);
        }
        if (ref) {
            QNetworkReply* r = ref.data();
            ref.clear();
            if (abortNow) {
                disconnectAndAbortReply(r, this);
            } else {
                QObject::disconnect(r, nullptr, this, nullptr);
                r->deleteLater();
            }
        }
    }

    void pumpOrderedChunks() {
        if (m_aborted || !m_stage1Reply.isNull() || !m_socket || m_socket->state() != QAbstractSocket::ConnectedState) return;
        const qint64 limitEnd = (m_targetEnd >= 0) ? m_targetEnd : ((m_totalSize > 0) ? m_totalSize - 1 : -1);

        while (m_socket->state() == QAbstractSocket::ConnectedState) {
            if (limitEnd >= 0 && m_nextExpectedByte > limitEnd) {
                finishAndClose();
                return;
            }
            if (m_totalSize > 0 && m_nextExpectedByte >= m_totalSize) {
                finishAndClose();
                return;
            }

            auto it = m_chunks.find(m_nextExpectedByte);
            if (it != m_chunks.end() && it.value() && it.value()->completed) {
                auto cf = it.value();
                m_chunks.erase(it);
                if (!cf->finalData.isEmpty()) {
                    m_socket->write(cf->finalData);
                }
                m_nextExpectedByte += cf->finalData.size();
                continue;
            }

            // Also check if another chunk in m_chunks covers m_nextExpectedByte (e.g. partial overlap)
            std::shared_ptr<ChunkFetch> covering;
            for (auto cit = m_chunks.begin(); cit != m_chunks.end(); ++cit) {
                if (cit.value() && cit.value()->completed &&
                    m_nextExpectedByte >= cit.value()->start && m_nextExpectedByte <= cit.value()->end) {
                    covering = cit.value();
                    m_chunks.erase(cit);
                    break;
                }
            }
            if (covering) {
                const qint64 rel = m_nextExpectedByte - covering->start;
                const QByteArray slice = covering->finalData.mid(static_cast<int>(rel));
                if (!slice.isEmpty()) {
                    m_socket->write(slice);
                }
                m_nextExpectedByte += slice.size();
                continue;
            }

            // Finally check RAM LRU cache in case a lookahead or prior request populated this offset
            LocalFailoverProxy::PrefetchSlot ramHit;
            if (m_owner && m_owner->takePrefetchWindow(m_key, m_nextExpectedByte, &ramHit) && !ramHit.data.isEmpty()) {
                const qint64 rel = m_nextExpectedByte - ramHit.startOffset;
                qint64 takeLen = ramHit.data.size() - rel;
                if (limitEnd >= 0) {
                    takeLen = qMin(takeLen, limitEnd - m_nextExpectedByte + 1);
                }
                if (takeLen > 0) {
                    const QByteArray slice = ramHit.data.mid(static_cast<int>(rel), static_cast<int>(takeLen));
                    m_socket->write(slice);
                    m_nextExpectedByte += slice.size();
                    continue;
                }
            }
            break;
        }
        armHedgeTimerForLeadChunk();
    }

    void cleanupInternal(bool abortSocket) {
        if (m_aborted) return;
        m_aborted = true;
        m_stage1StallTimer.stop();
        m_hedgeCheckTimer.stop();

        if (m_stage1Reply) {
            QNetworkReply* r = m_stage1Reply.data();
            m_stage1Reply.clear();
            if (m_owner) m_owner->releaseInflight(m_stage1Origin);
            disconnectAndAbortReply(r, this);
        }

        for (auto it = m_chunks.begin(); it != m_chunks.end(); ++it) {
            const auto& cf = it.value();
            if (!cf) continue;
            releaseReply(cf, true, true);
            releaseReply(cf, false, true);
        }
        m_chunks.clear();

        if (m_socket) {
            QObject::disconnect(m_socket, nullptr, this, nullptr);
            if (abortSocket && m_socket->state() != QAbstractSocket::UnconnectedState) {
                m_socket->abort();
            }
            m_socket.clear();
        }
    }

    LocalFailoverProxy* m_owner = nullptr;
    QNetworkAccessManager* m_nam = nullptr;
    QPointer<QTcpSocket> m_socket;
    QString m_key;
    LocalFailoverProxy::StreamEntry m_entry;
    QString m_method;
    qint64 m_startOff = 0;
    qint64 m_endOff = -1;
    bool m_hasEnd = false;
    bool m_hasRange = false;

    bool m_aborted = false;
    bool m_boundedSmall = false;
    bool m_headersSent = false;
    bool m_pipelineStarted = false;
    qint64 m_totalSize = -1;
    qint64 m_targetEnd = -1;
    qint64 m_nextExpectedByte = 0;
    QString m_contentType = QStringLiteral("application/octet-stream");

    // Stage 1 probe state
    QTimer m_stage1StallTimer;
    QPointer<QNetworkReply> m_stage1Reply;
    QString m_stage1Origin;
    QSet<QString> m_stage1FailedOrigins;
    int m_stage1Retries = 0;
    qint64 m_stage1Start = 0;
    qint64 m_stage1ReqEnd = -1;
    qint64 m_stage1Forwarded = 0;
    qint64 m_stage1SpeedBytes = 0;
    bool m_stage1OutcomeRecorded = false;
    bool m_stage1CappedAtProbe = false;
    QElapsedTimer m_stage1Clock;
    QElapsedTimer m_stage1SpeedClock;
    QByteArray m_stage1CacheBuf;

    // Stage 2 2 MiB chunk pipeline
    QMap<qint64, std::shared_ptr<ChunkFetch>> m_chunks;
    QTimer m_hedgeCheckTimer;
};

class ProxyServerWorker : public QObject {
    Q_OBJECT
public:
    explicit ProxyServerWorker(LocalFailoverProxy* owner) : m_owner(owner) {}

    ~ProxyServerWorker() override {
        stopListening();
    }

public slots:
    int startListening() {
        if (!m_nam) {
            m_nam = new QNetworkAccessManager(this);
            m_nam->setTransferTimeout(9000);
        }
        if (!m_server) {
            m_server = new QTcpServer(this);
            connect(m_server, &QTcpServer::newConnection, this, &ProxyServerWorker::onNewConnection);
        }
        if (m_server->isListening()) return m_server->serverPort();
        if (m_server->listen(QHostAddress::LocalHost, 0)) {
            return m_server->serverPort();
        }
        return 0;
    }

    void stopListening() {
        if (m_server && m_server->isListening()) {
            m_server->close();
        }
        const QList<StreamTransferSession*> sessions = m_activeSessions.values();
        m_activeSessions.clear();
        for (StreamTransferSession* sess : sessions) {
            if (sess) {
                QObject::disconnect(sess, &StreamTransferSession::sessionFinished, this, nullptr);
                sess->abortAndClose();
                sess->deleteLater();
            }
        }
        const QList<QTcpSocket*> clientSocks = m_activeClientSockets.values();
        m_activeClientSockets.clear();
        for (QTcpSocket* s : clientSocks) {
            if (!s) continue;
            QObject::disconnect(s, nullptr, this, nullptr);
            if (s->state() != QAbstractSocket::UnconnectedState) {
                s->abort();
            }
            s->deleteLater();
        }
        const QList<QNetworkReply*> prefetches = m_activePrefetchReplies.values();
        m_activePrefetchReplies.clear();
        for (QNetworkReply* r : prefetches) {
            disconnectAndAbortReply(r, this);
        }
        m_inFlightPrefetches.clear();
    }

    void prefetchKey(const QString& key, qint64 startOffset, qint64 maxBytes) {
        if (!m_owner || !m_nam || key.isEmpty() || maxBytes <= 0 || startOffset < 0) return;
        const QString dedupKey = key + QLatin1Char('@') + QString::number(startOffset);
        if (m_inFlightPrefetches.contains(dedupKey)) return;

        LocalFailoverProxy::StreamEntry entry;
        if (!m_owner->lookupEntry(key, &entry) || entry.isOffline) return;

        const QString origin = m_owner->selectNodeForChunk(entry, {}, false);
        if (origin.isEmpty()) return;

        m_inFlightPrefetches.insert(dedupKey);
        const qint64 clampedBytes = qBound<qint64>(65536LL, maxBytes, 4LL * 1024LL * 1024LL);
        const bool isPersonal = !entry.personalOrigin.isEmpty() &&
                                origin.compare(entry.personalOrigin, Qt::CaseInsensitive) == 0;
        const bool isCoord = !isPersonal && m_owner->isCoordinatorOrigin(origin, entry);
        const QString targetUrl = isPersonal
                                      ? entry.personalStreamUrl
                                      : LocalFailoverProxy::rewriteUrlToOrigin(entry.originalUrl, origin, isCoord);

        QNetworkRequest req{QUrl(targetUrl)};
        req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
        req.setHeader(QNetworkRequest::UserAgentHeader,
                      QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));
        req.setRawHeader("Range", QStringLiteral("bytes=%1-%2").arg(startOffset).arg(startOffset + clampedBytes - 1).toUtf8());

        QElapsedTimer clock;
        clock.start();
        QNetworkReply* reply = m_nam->get(req);
        m_activePrefetchReplies.insert(reply);
        m_owner->acquireInflight(origin);

        connect(reply, &QNetworkReply::finished, this, [this, reply, key, dedupKey, startOffset, origin, clock]() {
            m_activePrefetchReplies.remove(reply);
            m_inFlightPrefetches.remove(dedupKey);
            if (m_owner) m_owner->releaseInflight(origin);

            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const qint64 elapsedMs = qMax<qint64>(1, clock.elapsed());
            const QByteArray payload = (code == 200 || code == 206) ? safeReplyReadAll(reply) : QByteArray();

            if ((code == 200 || code == 206) && !payload.isEmpty() && m_owner) {
                const QString t1 = reply->hasRawHeader("X-Aurora-Tier1-Mirrors")
                                       ? QString::fromUtf8(reply->rawHeader("X-Aurora-Tier1-Mirrors"))
                                       : QString();
                const QString over = reply->hasRawHeader("X-Aurora-Overflow-Mirrors")
                                         ? QString::fromUtf8(reply->rawHeader("X-Aurora-Overflow-Mirrors"))
                                         : QString();
                const QString all = reply->hasRawHeader("X-Aurora-Mirrors")
                                        ? QString::fromUtf8(reply->rawHeader("X-Aurora-Mirrors"))
                                        : QString();
                if (!t1.isEmpty() || !over.isEmpty() || !all.isEmpty()) {
                    m_owner->ingestStreamMirrorHeaders(t1, over, all);
                }

                qint64 crStart = startOffset;
                qint64 crEnd = startOffset + payload.size() - 1;
                qint64 totalSize = -1;
                if (code == 206 && reply->hasRawHeader("Content-Range")) {
                    LocalFailoverProxy::parseContentRange(QString::fromUtf8(reply->rawHeader("Content-Range")), &crStart, &crEnd, &totalSize);
                } else if (code == 200) {
                    const QVariant cl = reply->header(QNetworkRequest::ContentLengthHeader);
                    if (cl.isValid() && cl.toLongLong() > 0) totalSize = cl.toLongLong();
                }
                if (totalSize > 0) {
                    m_owner->setKnownTotalSize(key, totalSize);
                }
                const QString ct = reply->hasRawHeader("Content-Type")
                                       ? QString::fromUtf8(reply->rawHeader("Content-Type"))
                                       : QStringLiteral("application/octet-stream");
                m_owner->storePrefetchWindow(key, crStart, totalSize, ct, payload);
                m_owner->recordMirrorOutcome(origin, true, elapsedMs);
                m_owner->recordTelemetry(origin, payload.size(), elapsedMs);
            } else if (code != 416 && m_owner) {
                m_owner->recordMirrorOutcome(origin, false, elapsedMs);
            }
            reply->deleteLater();
        });
    }

private slots:
    void onNewConnection() {
        if (!m_server) return;
        while (m_server->hasPendingConnections()) {
            QTcpSocket* sock = m_server->nextPendingConnection();
            if (!sock) continue;
            m_activeClientSockets.insert(sock);
            auto buf = std::make_shared<QByteArray>();
            auto handled = std::make_shared<bool>(false);
            connect(sock, &QTcpSocket::disconnected, this, [this, sock]() {
                m_activeClientSockets.remove(sock);
                sock->deleteLater();
            });
            connect(sock, &QTcpSocket::readyRead, this, [this, sock, buf, handled]() {
                if (*handled) return;
                buf->append(sock->readAll());
                const int hdrEnd = buf->indexOf("\r\n\r\n");
                if (hdrEnd < 0) {
                    if (buf->size() > 65536) sock->close();
                    return;
                }
                *handled = true;
                const QByteArray raw = buf->left(hdrEnd);
                buf->clear();
                handleClientRequest(sock, raw);
            });
        }
    }

private:
    void handleClientRequest(QTcpSocket* socket, const QByteArray& rawRequest) {
        const QList<QByteArray> lines = rawRequest.split('\n');
        if (lines.isEmpty()) {
            socket->write("HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n");
            socket->disconnectFromHost();
            return;
        }
        const QList<QByteArray> reqLine = lines.first().trimmed().split(' ');
        if (reqLine.size() < 2) {
            socket->write("HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n");
            socket->disconnectFromHost();
            return;
        }
        const QString method = QString::fromLatin1(reqLine.at(0)).toUpper();
        const QString reqPath = QUrl(QString::fromUtf8(reqLine.at(1))).path();

        QString rangeHdr;
        for (int i = 1; i < lines.size(); ++i) {
            const QByteArray l = lines.at(i).trimmed();
            const int col = l.indexOf(':');
            if (col > 0 && l.left(col).trimmed().compare("range", Qt::CaseInsensitive) == 0) {
                rangeHdr = QString::fromUtf8(l.mid(col + 1).trimmed());
                break;
            }
        }

        const QStringList parts = reqPath.split('/', Qt::SkipEmptyParts);
        if (parts.size() < 2 || !m_owner) {
            socket->write("HTTP/1.1 404 Not Found\r\nConnection: close\r\n\r\n");
            socket->disconnectFromHost();
            return;
        }
        const QString routeType = parts.at(0);
        const QString key = parts.at(1);

        LocalFailoverProxy::StreamEntry entry;
        if (!m_owner->lookupEntry(key, &entry)) {
            socket->write("HTTP/1.1 404 Not Found\r\nConnection: close\r\n\r\n");
            socket->disconnectFromHost();
            return;
        }

        if (routeType == QStringLiteral("offline") && entry.isOffline) {
            serveOfflineFile(socket, method, rangeHdr, entry);
            return;
        }

        qint64 startOff = 0;
        qint64 endOff = -1;
        bool hasEnd = false;
        const bool hasRange = LocalFailoverProxy::parseHttpRange(rangeHdr, &startOff, &endOff, &hasEnd);

        auto* sess = new StreamTransferSession(
            m_owner, m_nam, socket, key, entry, method, startOff, endOff, hasEnd, hasRange, this);
        m_activeSessions.insert(sess);
        connect(sess, &StreamTransferSession::sessionFinished, this, [this](StreamTransferSession* finishedSess) {
            m_activeSessions.remove(finishedSess);
            if (finishedSess) finishedSess->deleteLater();
        });
        sess->start();
    }

    void serveOfflineFile(QTcpSocket* socket, const QString& method, const QString& rangeHdr, const LocalFailoverProxy::StreamEntry& entry) {
        auto* file = new QFile(entry.localPath, socket);
        if (!file->open(QIODevice::ReadOnly)) {
            socket->write("HTTP/1.1 404 Not Found\r\nConnection: close\r\n\r\n");
            socket->disconnectFromHost();
            return;
        }
        const qint64 totalSize = file->size();
        qint64 start = 0;
        qint64 end = totalSize > 0 ? totalSize - 1 : 0;
        bool isRange = false;
        bool hasEnd = false;
        if (LocalFailoverProxy::parseHttpRange(rangeHdr, &start, &end, &hasEnd)) {
            isRange = true;
            if (!hasEnd || end >= totalSize) end = totalSize > 0 ? totalSize - 1 : 0;
            if (start >= totalSize && totalSize > 0) {
                socket->write("HTTP/1.1 416 Range Not Satisfiable\r\nContent-Range: bytes */" + QByteArray::number(totalSize) + "\r\nConnection: close\r\n\r\n");
                socket->disconnectFromHost();
                return;
            }
        }
        const qint64 len = (totalSize == 0) ? 0 : (end - start + 1);
        const QMimeDatabase db;
        QString mime = db.mimeTypeForFile(entry.localPath).name();
        if (mime.isEmpty()) mime = QStringLiteral("video/x-matroska");

        QByteArray hdr;
        hdr += isRange ? "HTTP/1.1 206 Partial Content\r\n" : "HTTP/1.1 200 OK\r\n";
        hdr += "Accept-Ranges: bytes\r\n";
        hdr += "Content-Type: " + mime.toUtf8() + "\r\n";
        hdr += "Content-Length: " + QByteArray::number(len) + "\r\n";
        if (isRange) {
            hdr += QStringLiteral("Content-Range: bytes %1-%2/%3\r\n").arg(start).arg(end).arg(totalSize).toUtf8();
        }
        hdr += "Connection: close\r\n\r\n";
        socket->write(hdr);

        if (method == QStringLiteral("HEAD") || len == 0) {
            socket->disconnectFromHost();
            return;
        }

        file->seek(start);
        auto remaining = std::make_shared<qint64>(len);
        QPointer<QTcpSocket> sockGuard(socket);
        auto pumpNext = [sockGuard, file, remaining]() {
            if (!sockGuard || sockGuard->state() != QAbstractSocket::ConnectedState) return;
            while (sockGuard->bytesToWrite() < 512 * 1024 && *remaining > 0) {
                const qint64 chunkSz = qMin<qint64>(128 * 1024, *remaining);
                const QByteArray chunk = file->read(chunkSz);
                if (chunk.isEmpty()) break;
                *remaining -= chunk.size();
                sockGuard->write(chunk);
            }
            if (*remaining <= 0) {
                sockGuard->disconnectFromHost();
            }
        };
        connect(socket, &QTcpSocket::bytesWritten, file, pumpNext);
        pumpNext();
    }

    LocalFailoverProxy* m_owner = nullptr;
    QTcpServer* m_server = nullptr;
    QNetworkAccessManager* m_nam = nullptr;
    QSet<QString> m_inFlightPrefetches;
    QSet<QNetworkReply*> m_activePrefetchReplies;
    QSet<QTcpSocket*> m_activeClientSockets;
    QSet<StreamTransferSession*> m_activeSessions;
};

LocalFailoverProxy::LocalFailoverProxy(QObject* parent) : QObject(parent) {
    m_worker = new ProxyServerWorker(this);
    m_worker->moveToThread(&m_workerThread);
    connect(&m_workerThread, &QThread::finished, m_worker, &QObject::deleteLater);
    m_workerThread.start();
}

LocalFailoverProxy::~LocalFailoverProxy() {
    stop();
    m_workerThread.quit();
    m_workerThread.wait(3000);
}

bool LocalFailoverProxy::start() {
    if (m_port.load() > 0) return true;
    int boundPort = 0;
    QMetaObject::invokeMethod(m_worker, "startListening", Qt::BlockingQueuedConnection, Q_RETURN_ARG(int, boundPort));
    m_port.store(boundPort);
    if (boundPort > 0) {
        emit proxyStarted();
        return true;
    }
    return false;
}

void LocalFailoverProxy::stop() {
    if (m_worker && m_workerThread.isRunning()) {
        QMetaObject::invokeMethod(m_worker, "stopListening", Qt::BlockingQueuedConnection);
    }
    m_port.store(0);
}

QString LocalFailoverProxy::activeNode() const {
    QMutexLocker lk(&m_mu);
    return m_activeNode;
}

QString LocalFailoverProxy::activeNodes() const {
    QMutexLocker lk(&m_mu);
    return m_activeNodes;
}

int LocalFailoverProxy::activeNodeCount() const {
    QMutexLocker lk(&m_mu);
    return m_activeNodeCount;
}

double LocalFailoverProxy::throughputMbps() const {
    QMutexLocker lk(&m_mu);
    return m_throughputMbps;
}

QString LocalFailoverProxy::clusterMode() const {
    QMutexLocker lk(&m_mu);
    return m_clusterMode;
}

void LocalFailoverProxy::setClusterMode(const QString& mode) {
    const QString lower = mode.trimmed().toLower();
    QString norm = QStringLiteral("balanced");
    if (lower == QStringLiteral("turbo") || lower == QStringLiteral("single") || lower == QStringLiteral("balanced")) {
        norm = lower;
    }
    bool changed = false;
    {
        QMutexLocker lk(&m_mu);
        if (m_clusterMode != norm) {
            m_clusterMode = norm;
            changed = true;
        }
    }
    if (changed) {
        emit telemetryChanged();
    }
}

void LocalFailoverProxy::clearManualMirrorOverride() {
    {
        QMutexLocker lk(&m_mu);
        m_preferredMirrorOffset = 0;
    }
    emit telemetryChanged();
}

QString LocalFailoverProxy::normalizeOriginRoot(const QString& rawUrl) {
    QString s = rawUrl.trimmed();
    while (s.endsWith(QLatin1Char('/'))) s.chop(1);
    if (s.isEmpty()) return {};
    const QUrl u(s);
    if (!u.isValid() || u.scheme().isEmpty() || u.host().isEmpty()) return {};
    const bool isDefaultPort = (u.scheme().compare(QStringLiteral("https"), Qt::CaseInsensitive) == 0 && (u.port() == -1 || u.port() == 443)) ||
                               (u.scheme().compare(QStringLiteral("http"), Qt::CaseInsensitive) == 0 && (u.port() == -1 || u.port() == 80));
    if (isDefaultPort || u.port() <= 0) {
        return QStringLiteral("%1://%2").arg(u.scheme().toLower(), u.host().toLower());
    }
    return QStringLiteral("%1://%2:%3").arg(u.scheme().toLower(), u.host().toLower()).arg(u.port());
}

void LocalFailoverProxy::setMirrorNodes(const QStringList& tier1, const QStringList& overflow, const QStringList& fallbackMirrors) {
    QMutexLocker lk(&m_mu);
    m_tier1Roots.clear();
    m_overflowRoots.clear();
    m_fallbackRoots.clear();
    m_mirrorRoots.clear();

    auto appendUniqueTo = [this](const QStringList& list, QStringList& dst) {
        for (const QString& raw : list) {
            const QString norm = normalizeOriginRoot(raw);
            if (!norm.isEmpty() && !dst.contains(norm, Qt::CaseInsensitive)) {
                dst.append(norm);
                if (!m_mirrorRoots.contains(norm, Qt::CaseInsensitive)) {
                    m_mirrorRoots.append(norm);
                }
            }
        }
    };
    appendUniqueTo(tier1, m_tier1Roots);
    for (const QString& raw : overflow) {
        const QString norm = normalizeOriginRoot(raw);
        if (!norm.isEmpty() && !m_tier1Roots.contains(norm, Qt::CaseInsensitive) &&
            !m_overflowRoots.contains(norm, Qt::CaseInsensitive)) {
            m_overflowRoots.append(norm);
            if (!m_mirrorRoots.contains(norm, Qt::CaseInsensitive)) {
                m_mirrorRoots.append(norm);
            }
        }
    }
    for (const QString& raw : fallbackMirrors) {
        const QString norm = normalizeOriginRoot(raw);
        if (!norm.isEmpty() && !m_tier1Roots.contains(norm, Qt::CaseInsensitive) &&
            !m_overflowRoots.contains(norm, Qt::CaseInsensitive) &&
            !m_fallbackRoots.contains(norm, Qt::CaseInsensitive)) {
            m_fallbackRoots.append(norm);
            if (!m_mirrorRoots.contains(norm, Qt::CaseInsensitive)) {
                m_mirrorRoots.append(norm);
            }
        }
    }

    m_preferredMirrorOffset = 0;
    if (!m_mirrorRoots.isEmpty()) {
        m_activeNode = formatHostForDisplay(m_mirrorRoots.first(), false);
        recomputeActiveNodesLocked();
        lk.unlock();
        emit telemetryChanged();
    }
}

void LocalFailoverProxy::ingestStreamMirrorHeaders(const QString& tier1Hdr, const QString& overflowHdr, const QString& allHdr) {
    const QStringList t1 = parseCommaOriginHeader(tier1Hdr);
    const QStringList over = parseCommaOriginHeader(overflowHdr);
    const QStringList all = parseCommaOriginHeader(allHdr);
    if (t1.isEmpty() && over.isEmpty() && all.isEmpty()) return;

    bool changed = false;
    {
        QMutexLocker lk(&m_mu);
        QStringList nextT1 = t1.isEmpty() ? m_tier1Roots : t1;
        QStringList nextOver = over;
        QStringList nextFallback = m_fallbackRoots;

        if (!over.isEmpty()) {
            QStringList filtered;
            for (const QString& o : over) {
                if (!nextT1.contains(o, Qt::CaseInsensitive) && !filtered.contains(o, Qt::CaseInsensitive)) {
                    filtered.append(o);
                }
            }
            nextOver = filtered;
        } else if (!all.isEmpty()) {
            nextOver = m_overflowRoots;
            for (const QString& o : all) {
                if (!nextT1.contains(o, Qt::CaseInsensitive) && !nextOver.contains(o, Qt::CaseInsensitive)) {
                    nextOver.append(o);
                }
            }
        }

        QStringList combined;
        for (const QString& s : nextT1) {
            if (!combined.contains(s, Qt::CaseInsensitive)) combined.append(s);
        }
        for (const QString& s : nextOver) {
            if (!combined.contains(s, Qt::CaseInsensitive)) combined.append(s);
        }
        for (const QString& s : nextFallback) {
            if (!combined.contains(s, Qt::CaseInsensitive)) combined.append(s);
        }

        if (nextT1 != m_tier1Roots || nextOver != m_overflowRoots || combined != m_mirrorRoots) {
            m_tier1Roots = nextT1;
            m_overflowRoots = nextOver;
            m_mirrorRoots = combined;
            changed = true;
        }
    }
    if (changed) {
        QMetaObject::invokeMethod(this, &LocalFailoverProxy::telemetryChanged, Qt::QueuedConnection);
    }
}

QStringList LocalFailoverProxy::allMirrorRoots() const {
    QMutexLocker lk(&m_mu);
    return m_mirrorRoots;
}

QString LocalFailoverProxy::rewriteUrlToMirror(const QString& originalUrl, const QString& mirrorBaseUrl) {
    return rewriteUrlToOrigin(originalUrl, mirrorBaseUrl, false);
}

QString LocalFailoverProxy::rewriteUrlToOrigin(const QString& originalUrl, const QString& targetBaseUrl, bool isCoordinatorOrigin) {
    const QUrl orig(originalUrl.trimmed());
    const QUrl mir(targetBaseUrl.trimmed());
    if (!orig.isValid() || !mir.isValid() || mir.host().isEmpty()) {
        return originalUrl;
    }
    const QString path = orig.path();
    if (!path.startsWith(QStringLiteral("/stream/")) && !path.startsWith(QStringLiteral("/dl/"))) {
        return originalUrl;
    }
    QUrl out = orig;
    out.setScheme(mir.scheme());
    out.setHost(mir.host());
    out.setPort(mir.port());
    QUrlQuery q(out);
    q.removeAllQueryItems(QStringLiteral("local"));
    if (isCoordinatorOrigin) {
        q.addQueryItem(QStringLiteral("local"), QStringLiteral("1"));
    }
    out.setQuery(q);
    return out.toString();
}

bool LocalFailoverProxy::isCoordinatorOrigin(const QString& originRoot, const StreamEntry& entry) const {
    const QString norm = normalizeOriginRoot(originRoot);
    const QString entryOrigin = normalizeOriginRoot(entry.originalUrl);
    if (norm.isEmpty() || entryOrigin.isEmpty() || norm.compare(entryOrigin, Qt::CaseInsensitive) != 0) {
        return false;
    }
    QMutexLocker lk(&m_mu);
    if (m_tier1Roots.contains(norm, Qt::CaseInsensitive) ||
        m_overflowRoots.contains(norm, Qt::CaseInsensitive)) {
        return false;
    }
    return true;
}

QStringList LocalFailoverProxy::buildCandidateUrls(const QString& primaryUrl, const QStringList& extras) const {
    QStringList ordered;
    auto addClean = [&ordered](const QString& u) {
        const QString c = u.trimmed();
        if (!c.isEmpty() && !ordered.contains(c)) ordered.append(c);
    };

    QStringList allMirrors;
    QStringList t1Copy;
    QStringList overCopy;
    QHash<QString, MirrorHealthStat> healthCopy;
    {
        QMutexLocker lk(&m_mu);
        allMirrors = m_mirrorRoots;
        t1Copy = m_tier1Roots;
        overCopy = m_overflowRoots;
        healthCopy = m_mirrorHealth;
    }
    for (const QString& ex : extras) {
        const QString norm = normalizeOriginRoot(ex);
        if (!norm.isEmpty() && !allMirrors.contains(norm, Qt::CaseInsensitive)) {
            allMirrors.append(norm);
        }
    }

    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    struct RankedMirror {
        QString root;
        int origIdx = 0;
        double score = 0.0;
    };
    QList<RankedMirror> ranked;
    ranked.reserve(allMirrors.size());
    for (int i = 0; i < allMirrors.size(); ++i) {
        const QString& root = allMirrors.at(i);
        const MirrorHealthStat st = healthCopy.value(root);
        double score = t1Copy.contains(root, Qt::CaseInsensitive) ? 24.0 : 20.0;
        if (st.cooldownUntilMs > nowMs) {
            score -= 10000.0;
        }
        score -= st.consecutiveFailures * 500.0;
        if (st.ewmaMbps > 0.05) {
            score = st.ewmaMbps;
        }
        score /= (1.0 + static_cast<double>(st.inflightChunks) * 2.0);
        if (st.ewmaTtfbMs > 0.0) {
            score -= qMin(10.0, st.ewmaTtfbMs * 0.005);
        }
        ranked.append({root, i, score});
    }
    std::stable_sort(ranked.begin(), ranked.end(), [](const RankedMirror& a, const RankedMirror& b) {
        if (qAbs(a.score - b.score) > 0.05) return a.score > b.score;
        return a.origIdx < b.origIdx;
    });
    for (const auto& r : ranked) {
        const bool isCoord = !t1Copy.contains(r.root, Qt::CaseInsensitive) &&
                             !overCopy.contains(r.root, Qt::CaseInsensitive) &&
                             r.root.compare(normalizeOriginRoot(primaryUrl), Qt::CaseInsensitive) == 0;
        addClean(rewriteUrlToOrigin(primaryUrl, r.root, isCoord));
    }
    const QString primOrigin = normalizeOriginRoot(primaryUrl);
    const bool primIsCoord = !primOrigin.isEmpty() &&
                             !t1Copy.contains(primOrigin, Qt::CaseInsensitive) &&
                             !overCopy.contains(primOrigin, Qt::CaseInsensitive);
    addClean(primIsCoord ? rewriteUrlToOrigin(primaryUrl, primOrigin, true) : primaryUrl);
    return ordered;
}

QString LocalFailoverProxy::selectNodeForChunk(const StreamEntry& entry, const QSet<QString>& excludeOrigins, bool isHedge, int* healthyTier1CountOut) {
    QMutexLocker lk(&m_mu);
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();

    auto isHealthy = [this, nowMs](const QString& root) -> bool {
        if (!m_mirrorHealth.contains(root)) return true;
        const MirrorHealthStat& st = m_mirrorHealth[root];
        return st.cooldownUntilMs <= nowMs;
    };

    // 3-way Personal Channel Bridge routing hook
    if (!entry.personalOrigin.isEmpty() && entry.routingMode != QStringLiteral("server")) {
        if (entry.routingMode == QStringLiteral("strict")) {
            if (healthyTier1CountOut) *healthyTier1CountOut = 1;
            return excludeOrigins.contains(entry.personalOrigin) ? QString() : entry.personalOrigin;
        }
        // "auto": try Personal first (skip hedging onto it; fall back seamlessly to cluster on error/cooldown!)
        if (!isHedge && !excludeOrigins.contains(entry.personalOrigin) && isHealthy(entry.personalOrigin)) {
            if (healthyTier1CountOut) *healthyTier1CountOut = 1;
            return entry.personalOrigin;
        }
    }

    QStringList healthyT1;
    for (const QString& root : m_tier1Roots) {
        if (!excludeOrigins.contains(root) && isHealthy(root)) {
            healthyT1.append(root);
        }
    }
    if (healthyTier1CountOut) {
        int totalHealthyT1 = 0;
        for (const QString& root : m_tier1Roots) {
            if (isHealthy(root)) ++totalHealthyT1;
        }
        *healthyTier1CountOut = totalHealthyT1;
    }

    QStringList tier2All = m_overflowRoots;
    for (const QString& f : m_fallbackRoots) {
        if (!m_tier1Roots.contains(f, Qt::CaseInsensitive) && !tier2All.contains(f, Qt::CaseInsensitive)) {
            tier2All.append(f);
        }
    }
    for (const QString& ex : entry.extraMirrors) {
        const QString norm = normalizeOriginRoot(ex);
        if (!norm.isEmpty() && !m_tier1Roots.contains(norm, Qt::CaseInsensitive) &&
            !tier2All.contains(norm, Qt::CaseInsensitive)) {
            tier2All.append(norm);
        }
    }

    QStringList healthyT2;
    for (const QString& root : tier2All) {
        if (!excludeOrigins.contains(root) && isHealthy(root)) {
            healthyT2.append(root);
        }
    }

    QStringList pool;
    if (m_clusterMode == QStringLiteral("turbo")) {
        pool = healthyT1 + healthyT2;
    } else if (m_clusterMode == QStringLiteral("single")) {
        pool = !healthyT1.isEmpty() ? healthyT1 : healthyT2;
    } else {
        // "balanced" (default): start with healthy Tier-1; expand to Tier-2 when <2 Tier-1 healthy,
        // minInflight(healthyTier1) >= 2, hedging a slow Tier-1 chunk, or no healthy Tier-1 remains.
        int minInflightT1 = std::numeric_limits<int>::max();
        for (const QString& r : healthyT1) {
            minInflightT1 = qMin(minInflightT1, m_mirrorHealth.value(r).inflightChunks);
        }
        const bool expandTier2 = (healthyT1.size() < 2) ||
                                 (minInflightT1 >= 2) ||
                                 isHedge ||
                                 healthyT1.isEmpty();
        pool = healthyT1;
        if (expandTier2) {
            pool.append(healthyT2);
        }
    }

    // Fallback to cooled-down non-excluded mirrors if pool empty
    if (pool.isEmpty()) {
        for (const QString& r : m_mirrorRoots) {
            if (!excludeOrigins.contains(r) && !pool.contains(r)) pool.append(r);
        }
        for (const QString& ex : entry.extraMirrors) {
            const QString norm = normalizeOriginRoot(ex);
            if (!norm.isEmpty() && !excludeOrigins.contains(norm) && !pool.contains(norm)) pool.append(norm);
        }
    }

    // Last resort: Coordinator origin of entry.originalUrl
    const QString coordOrigin = normalizeOriginRoot(entry.originalUrl);
    if (pool.isEmpty() && !coordOrigin.isEmpty() && !excludeOrigins.contains(coordOrigin)) {
        pool.append(coordOrigin);
    }
    if (pool.isEmpty()) {
        // Even if excluded, fall back to all known mirrors or coordOrigin rather than returning nothing
        if (!m_mirrorRoots.isEmpty()) pool = m_mirrorRoots;
        else if (!coordOrigin.isEmpty()) pool.append(coordOrigin);
    }
    if (pool.isEmpty()) return {};

    // Compute median tested bandwidth for neutral optimistic prior on untested nodes
    QList<double> testedMbps;
    for (const QString& r : pool) {
        const double bw = m_mirrorHealth.value(r).ewmaMbps;
        if (bw > 0.05) testedMbps.append(bw);
    }
    double neutralPriorMbps = 24.0;
    if (!testedMbps.isEmpty()) {
        std::sort(testedMbps.begin(), testedMbps.end());
        neutralPriorMbps = qMax(8.0, testedMbps.at(testedMbps.size() / 2));
    }

    int minInflightPool = std::numeric_limits<int>::max();
    for (const QString& r : pool) {
        minInflightPool = qMin(minInflightPool, m_mirrorHealth.value(r).inflightChunks);
    }

    QString chosen = pool.first();
    double bestScore = -1.0;
    const int totalRecent = qMax(1, m_totalRecentDispatches);

    if (m_clusterMode == QStringLiteral("single")) {
        // Sticky Single Node: honor the preferred slot as long as it is not on cooldown,
        // so tested TTFB/EWMA jitter never jumps traffic away to untested siblings.
        const int pinIdx = ((m_preferredMirrorOffset % pool.size()) + pool.size()) % pool.size();
        const QString& pinRoot = pool.at(pinIdx);
        if (m_mirrorHealth.value(pinRoot).cooldownUntilMs <= nowMs) {
            chosen = pinRoot;
        } else {
            for (const QString& root : pool) {
                if (m_mirrorHealth.value(root).cooldownUntilMs <= nowMs) {
                    chosen = root;
                    break;
                }
            }
        }
    } else {
        for (int i = 0; i < pool.size(); ++i) {
            const QString& root = pool.at(i);
            const MirrorHealthStat st = m_mirrorHealth.value(root);
            const double effMbps = (st.ewmaMbps > 0.05) ? st.ewmaMbps : neutralPriorMbps;
            const double ttfbFactor = (st.ewmaTtfbMs > 0.0) ? (1.0 / (1.0 + st.ewmaTtfbMs / 1200.0)) : 1.0;
            const double cooldownPenalty = (st.cooldownUntilMs > nowMs) ? 0.02 : 1.0;

            // Anti-pinning striping: heavily favor minimum inflight and alternate sequential chunks
            const double inflightDiv = 1.0 + static_cast<double>(st.inflightChunks) * 2.0;
            const double recentShare = static_cast<double>(st.recentDispatches) / static_cast<double>(totalRecent);
            const double recentDiv = 1.0 + recentShare * 3.0;
            const double idleBoost = (st.inflightChunks == minInflightPool) ? 2.0 : 1.0;
            const double score = (effMbps * ttfbFactor * cooldownPenalty * idleBoost) / (inflightDiv * recentDiv);

            if (score > bestScore) {
                bestScore = score;
                chosen = root;
            }
        }
    }

    MirrorHealthStat& chosenSt = m_mirrorHealth[chosen];
    chosenSt.recentDispatches += 1;
    chosenSt.lastDispatchedChunkMs = nowMs;
    m_totalRecentDispatches += 1;
    if (m_totalRecentDispatches > 64) {
        int newTotal = 0;
        for (auto it = m_mirrorHealth.begin(); it != m_mirrorHealth.end(); ++it) {
            it->recentDispatches /= 2;
            newTotal += it->recentDispatches;
        }
        m_totalRecentDispatches = newTotal;
    }

    return chosen;
}

void LocalFailoverProxy::acquireInflight(const QString& originRoot) {
    const QString key = normalizeOriginRoot(originRoot);
    if (key.isEmpty()) return;
    {
        QMutexLocker lk(&m_mu);
        MirrorHealthStat& st = m_mirrorHealth[key];
        st.inflightChunks += 1;
        st.lastActiveMs = QDateTime::currentMSecsSinceEpoch();
        recomputeActiveNodesLocked();
    }
    QMetaObject::invokeMethod(this, &LocalFailoverProxy::telemetryChanged, Qt::QueuedConnection);
}

void LocalFailoverProxy::releaseInflight(const QString& originRoot) {
    const QString key = normalizeOriginRoot(originRoot);
    if (key.isEmpty()) return;
    {
        QMutexLocker lk(&m_mu);
        auto it = m_mirrorHealth.find(key);
        if (it != m_mirrorHealth.end() && it->inflightChunks > 0) {
            it->inflightChunks -= 1;
        }
        recomputeActiveNodesLocked();
    }
    QMetaObject::invokeMethod(this, &LocalFailoverProxy::telemetryChanged, Qt::QueuedConnection);
}

QString LocalFailoverProxy::activeRouteKind() const {
    QMutexLocker lk(&m_mu);
    return m_activeRouteKind;
}

QString LocalFailoverProxy::registerStream(const QString& streamUrl, const QStringList& extraMirrors, const QString& fileNameHint) {
    return registerStreamWithPersonal(streamUrl, QString(), QStringLiteral("server"), extraMirrors, fileNameHint);
}

QString LocalFailoverProxy::registerStreamWithPersonal(const QString& streamUrl, const QString& personalUrl, const QString& routingMode,
                                                       const QStringList& extraMirrors, const QString& fileNameHint) {
    if (m_port.load() <= 0) start();
    const QString key = QUuid::createUuid().toString(QUuid::WithoutBraces);
    StreamEntry entry;
    entry.originalUrl = streamUrl.trimmed();
    QString normMode = routingMode.trimmed().toLower();
    if (normMode != QStringLiteral("strict") && normMode != QStringLiteral("server")) {
        normMode = QStringLiteral("auto");
    }
    entry.routingMode = normMode;
    if (normMode != QStringLiteral("server") && !personalUrl.trimmed().isEmpty()) {
        entry.personalStreamUrl = personalUrl.trimmed();
        entry.personalOrigin = normalizeOriginRoot(entry.personalStreamUrl);
    }
    entry.extraMirrors = extraMirrors;
    entry.candidateUrls = (normMode == QStringLiteral("strict") && !entry.personalStreamUrl.isEmpty())
                              ? QStringList{entry.personalStreamUrl}
                              : buildCandidateUrls(entry.originalUrl, extraMirrors);
    entry.fileName = fileNameHint.trimmed().isEmpty() ? QStringLiteral("stream.mkv") : fileNameHint.trimmed();
    {
        QMutexLocker lk(&m_mu);
        if (m_entries.size() > 256) m_entries.clear();
        m_entries.insert(key, entry);
        if (!entry.personalOrigin.isEmpty()) {
            m_personalActiveOrigin = entry.personalOrigin;
            m_activeRouteKind = QStringLiteral("personal");
            m_activeNode = QStringLiteral("Personal");
            m_activeNodes = QStringLiteral("Personal");
            m_activeNodeCount = 1;
        } else {
            m_personalActiveOrigin.clear();
            m_activeRouteKind = QStringLiteral("cluster");
        }
    }
    return QStringLiteral("%1/s/%2/%3").arg(baseUrl(), key, QString::fromUtf8(QUrl::toPercentEncoding(entry.fileName)));
}

QString LocalFailoverProxy::registerOfflineFile(const QString& localFilePath) {
    if (m_port.load() <= 0) start();
    const QFileInfo fi(localFilePath);
    const QString key = QUuid::createUuid().toString(QUuid::WithoutBraces);
    StreamEntry entry;
    entry.isOffline = true;
    entry.localPath = fi.absoluteFilePath();
    entry.fileName = fi.fileName();
    {
        QMutexLocker lk(&m_mu);
        if (m_entries.size() > 256) m_entries.clear();
        m_entries.insert(key, entry);
    }
    return QStringLiteral("%1/offline/%2/%3").arg(baseUrl(), key, QString::fromUtf8(QUrl::toPercentEncoding(entry.fileName)));
}

bool LocalFailoverProxy::lookupEntry(const QString& key, StreamEntry* out) const {
    QMutexLocker lk(&m_mu);
    if (!m_entries.contains(key)) return false;
    if (out) *out = m_entries.value(key);
    return true;
}

qint64 LocalFailoverProxy::knownTotalSize(const QString& key) const {
    QMutexLocker lk(&m_mu);
    return m_knownTotalSizes.value(key, -1);
}

void LocalFailoverProxy::setKnownTotalSize(const QString& key, qint64 totalSize) {
    if (key.isEmpty() || totalSize <= 0) return;
    QMutexLocker lk(&m_mu);
    if (m_knownTotalSizes.size() > 512) m_knownTotalSizes.clear();
    m_knownTotalSizes.insert(key, totalSize);
}

QString LocalFailoverProxy::switchToNextMirror() {
    QString active;
    {
        QMutexLocker lk(&m_mu);
        if (m_mirrorRoots.isEmpty()) return m_activeNode;
        const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
        // Temporarily cool down the current active/primary node (25s) and advance preferred offset
        // for this session without setting a permanent cross-title global pin.
        const int curIdx = ((m_preferredMirrorOffset % m_mirrorRoots.size()) + m_mirrorRoots.size()) % m_mirrorRoots.size();
        const QString curRoot = m_mirrorRoots.at(curIdx);
        MirrorHealthStat& curSt = m_mirrorHealth[curRoot];
        curSt.cooldownUntilMs = qMax(curSt.cooldownUntilMs, nowMs + 25000);

        m_preferredMirrorOffset = (curIdx + 1) % m_mirrorRoots.size();
        const QString nextRoot = m_mirrorRoots.at(m_preferredMirrorOffset);
        m_activeNode = formatHostForDisplay(nextRoot, false);
        m_activeNodes = m_activeNode;
        m_activeNodeCount = 1;
        active = m_activeNode;
    }
    emit telemetryChanged();
    return active;
}

void LocalFailoverProxy::prefetchStream(const QString& proxyOrOriginalUrl, qint64 maxBytes) {
    if (m_port.load() <= 0 && !start()) return;
    const QString trimmed = proxyOrOriginalUrl.trimmed();
    if (trimmed.isEmpty() || !m_worker) return;

    QString targetKey;
    const QUrl u(trimmed);
    const QStringList parts = u.path().split('/', Qt::SkipEmptyParts);
    if (parts.size() >= 2 && parts.at(0) == QStringLiteral("s")) {
        targetKey = parts.at(1);
    } else {
        QMutexLocker lk(&m_mu);
        for (auto it = m_entries.constBegin(); it != m_entries.constEnd(); ++it) {
            if (it.value().originalUrl == trimmed && !it.value().isOffline) {
                targetKey = it.key();
                break;
            }
        }
    }
    if (targetKey.isEmpty()) {
        const QString regUrl = registerStream(trimmed);
        const QStringList regParts = QUrl(regUrl).path().split('/', Qt::SkipEmptyParts);
        if (regParts.size() >= 2) targetKey = regParts.at(1);
    }
    if (!targetKey.isEmpty()) {
        QMetaObject::invokeMethod(m_worker, "prefetchKey", Qt::QueuedConnection,
                                  Q_ARG(QString, targetKey),
                                  Q_ARG(qint64, 0),
                                  Q_ARG(qint64, maxBytes));
    }
}

QVariantMap LocalFailoverProxy::mirrorHealthSnapshot() const {
    QMutexLocker lk(&m_mu);
    QVariantMap out;
    for (auto it = m_mirrorHealth.constBegin(); it != m_mirrorHealth.constEnd(); ++it) {
        QVariantMap item;
        item.insert(QStringLiteral("ewma_mbps"), it.value().ewmaMbps);
        item.insert(QStringLiteral("ewma_ttfb_ms"), it.value().ewmaTtfbMs);
        item.insert(QStringLiteral("failures"), it.value().consecutiveFailures);
        item.insert(QStringLiteral("inflight"), it.value().inflightChunks);
        item.insert(QStringLiteral("dispatches"), it.value().recentDispatches);
        out.insert(it.key(), item);
    }
    return out;
}

bool LocalFailoverProxy::parseContentRange(const QString& contentRangeHeader, qint64* startOut, qint64* endOut, qint64* totalSizeOut) {
    if (startOut) *startOut = 0;
    if (endOut) *endOut = -1;
    if (totalSizeOut) *totalSizeOut = -1;
    static const QRegularExpression re(QStringLiteral("^bytes\\s+(\\d+)-(\\d+)/(\\d+|\\*)$"), QRegularExpression::CaseInsensitiveOption);
    const QRegularExpressionMatch m = re.match(contentRangeHeader.trimmed());
    if (!m.hasMatch()) return false;
    bool okS = false, okE = false;
    const qint64 s = m.captured(1).toLongLong(&okS);
    const qint64 e = m.captured(2).toLongLong(&okE);
    if (!okS || !okE || e < s) return false;
    if (startOut) *startOut = s;
    if (endOut) *endOut = e;
    if (m.captured(3) != QStringLiteral("*")) {
        bool okT = false;
        const qint64 tot = m.captured(3).toLongLong(&okT);
        if (okT && tot > 0 && totalSizeOut) *totalSizeOut = tot;
    }
    return true;
}

bool LocalFailoverProxy::takePrefetchWindow(const QString& key, qint64 requestStart, PrefetchSlot* out) const {
    if (key.isEmpty()) return false;
    QMutexLocker lk(&m_mu);
    const qint64 alignedStart = (requestStart / kChunkBytes) * kChunkBytes;
    const QString exactKey = key + QLatin1Char('@') + QString::number(alignedStart);
    auto exactIt = m_prefetchCache.find(exactKey);
    if (exactIt != m_prefetchCache.end()) {
        const PrefetchSlot& s = exactIt.value();
        const bool hitRange = (requestStart >= s.startOffset) && (requestStart < s.startOffset + s.data.size());
        const bool hitPastEof = (s.totalSize > 0 && requestStart >= s.totalSize);
        if (hitRange || hitPastEof) {
            exactIt->touchedMs = QDateTime::currentMSecsSinceEpoch();
            if (out) *out = *exactIt;
            return true;
        }
    }

    for (auto it = m_prefetchCache.begin(); it != m_prefetchCache.end(); ++it) {
        const PrefetchSlot& s = it.value();
        if (s.streamKey != key) continue;
        const bool hitRange = (requestStart >= s.startOffset) && (requestStart < s.startOffset + s.data.size());
        const bool hitPastEof = (s.totalSize > 0 && requestStart >= s.totalSize);
        if (hitRange || hitPastEof) {
            it->touchedMs = QDateTime::currentMSecsSinceEpoch();
            if (out) *out = *it;
            return true;
        }
    }
    return false;
}

void LocalFailoverProxy::storePrefetchWindow(const QString& key, qint64 startOffset, qint64 totalSize, const QString& contentType, const QByteArray& data) {
    if (key.isEmpty() || data.isEmpty() || data.size() > 6LL * 1024LL * 1024LL) return;
    const QString cacheKey = key + QLatin1Char('@') + QString::number(startOffset);
    QMutexLocker lk(&m_mu);
    if (m_prefetchCache.contains(cacheKey)) {
        m_prefetchTotalBytes -= m_prefetchCache.value(cacheKey).data.size();
        m_prefetchCache.remove(cacheKey);
    }
    while (m_prefetchTotalBytes + data.size() > kRamCacheMaxBytes && !m_prefetchCache.isEmpty()) {
        QString oldestKey;
        qint64 oldestTs = std::numeric_limits<qint64>::max();
        for (auto it = m_prefetchCache.constBegin(); it != m_prefetchCache.constEnd(); ++it) {
            if (it.value().touchedMs < oldestTs) {
                oldestTs = it.value().touchedMs;
                oldestKey = it.key();
            }
        }
        if (oldestKey.isEmpty()) break;
        m_prefetchTotalBytes -= m_prefetchCache.value(oldestKey).data.size();
        m_prefetchCache.remove(oldestKey);
    }
    PrefetchSlot slot;
    slot.streamKey = key;
    slot.startOffset = startOffset;
    slot.totalSize = totalSize;
    slot.contentType = contentType;
    slot.data = data;
    slot.touchedMs = QDateTime::currentMSecsSinceEpoch();
    m_prefetchCache.insert(cacheKey, slot);
    m_prefetchTotalBytes += data.size();
}

void LocalFailoverProxy::recordMirrorOutcome(const QString& originRoot, bool ok, qint64 ttfbMs) {
    const QString key = normalizeOriginRoot(originRoot);
    if (key.isEmpty()) return;
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    QMutexLocker lk(&m_mu);
    MirrorHealthStat& st = m_mirrorHealth[key];
    if (ok) {
        st.healthy = true;
        st.consecutiveFailures = 0;
        st.consecutiveHedgeLosses = 0;
        st.cooldownUntilMs = 0;
        if (ttfbMs > 0) {
            st.ewmaTtfbMs = st.ewmaTtfbMs > 0.1 ? (st.ewmaTtfbMs * 0.65 + static_cast<double>(ttfbMs) * 0.35)
                                                : static_cast<double>(ttfbMs);
        }
    } else {
        st.consecutiveFailures += 1;
        if (st.consecutiveFailures >= 2) {
            st.healthy = false;
            st.cooldownUntilMs = nowMs + 25000;
        }
    }
}

void LocalFailoverProxy::recordHedgeLoss(const QString& originRoot) {
    const QString key = normalizeOriginRoot(originRoot);
    if (key.isEmpty()) return;
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    QMutexLocker lk(&m_mu);
    MirrorHealthStat& st = m_mirrorHealth[key];
    st.consecutiveHedgeLosses += 1;
    if (st.ewmaMbps > 0.05) {
        st.ewmaMbps = qMax(0.5, st.ewmaMbps * 0.65);
    }
    if (!m_tier1Roots.contains(key, Qt::CaseInsensitive) || st.consecutiveHedgeLosses >= 2) {
        st.cooldownUntilMs = qMax(st.cooldownUntilMs, nowMs + 30000);
    }
}

bool LocalFailoverProxy::parseHttpRange(const QString& rangeHeader, qint64* startOut, qint64* endOut, bool* hasEndOut) {
    if (startOut) *startOut = 0;
    if (endOut) *endOut = -1;
    if (hasEndOut) *hasEndOut = false;

    const QString h = rangeHeader.trimmed();
    if (h.isEmpty()) return false;
    static const QRegularExpression re(QStringLiteral("^bytes=(\\d*)-(\\d*)$"), QRegularExpression::CaseInsensitiveOption);
    const QRegularExpressionMatch m = re.match(h);
    if (!m.hasMatch()) return false;
    const QString sStr = m.captured(1);
    const QString eStr = m.captured(2);
    if (sStr.isEmpty()) return false;
    bool okS = false;
    const qint64 start = sStr.toLongLong(&okS);
    if (!okS || start < 0) return false;
    if (startOut) *startOut = start;
    if (!eStr.isEmpty()) {
        bool okE = false;
        const qint64 end = eStr.toLongLong(&okE);
        if (okE && end >= start) {
            if (endOut) *endOut = end;
            if (hasEndOut) *hasEndOut = true;
        }
    }
    return true;
}

void LocalFailoverProxy::recomputeActiveNodesLocked() {
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    QStringList activeOrigins;
    bool hasPersonal = false;
    bool hasCluster = false;
    for (auto it = m_mirrorHealth.constBegin(); it != m_mirrorHealth.constEnd(); ++it) {
        if (it.value().inflightChunks > 0 || (it.value().lastActiveMs > 0 && (nowMs - it.value().lastActiveMs) <= 4500)) {
            activeOrigins.append(it.key());
            if (!m_personalActiveOrigin.isEmpty() &&
                it.key().compare(m_personalActiveOrigin, Qt::CaseInsensitive) == 0) {
                hasPersonal = true;
            } else {
                hasCluster = true;
            }
        }
    }
    if (activeOrigins.isEmpty() && !m_activeNode.isEmpty()) {
        m_activeNodes = m_activeNode;
        m_activeNodeCount = 1;
        return;
    }
    m_activeNodeCount = activeOrigins.size();
    if (hasPersonal && !hasCluster) {
        m_activeRouteKind = QStringLiteral("personal");
    } else if (hasCluster) {
        m_activeRouteKind = QStringLiteral("cluster");
    }
    if (activeOrigins.isEmpty()) {
        m_activeNodes.clear();
    } else if (activeOrigins.size() == 1) {
        const QString& only = activeOrigins.first();
        m_activeNodes = (!m_personalActiveOrigin.isEmpty() &&
                         only.compare(m_personalActiveOrigin, Qt::CaseInsensitive) == 0)
                            ? QStringLiteral("Personal")
                            : formatHostForDisplay(only, false);
    } else {
        QStringList labels;
        labels.reserve(activeOrigins.size());
        for (const QString& o : activeOrigins) {
            if (!m_personalActiveOrigin.isEmpty() &&
                o.compare(m_personalActiveOrigin, Qt::CaseInsensitive) == 0) {
                labels.append(QStringLiteral("Personal"));
            } else {
                labels.append(formatHostForDisplay(o, true));
            }
        }
        m_activeNodes = QStringLiteral("%1 Nodes (%2)").arg(activeOrigins.size()).arg(labels.join(QStringLiteral(", ")));
    }
}

void LocalFailoverProxy::recordTelemetry(const QString& originRoot, qint64 deltaBytes, qint64 elapsedMs) {
    if (elapsedMs <= 0) return;
    const double mbps = (static_cast<double>(deltaBytes) * 8.0) / (static_cast<double>(elapsedMs) * 1000.0);
    const QString key = normalizeOriginRoot(originRoot);
    {
        QMutexLocker lk(&m_mu);
        const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
        const bool isPersonal = !m_personalActiveOrigin.isEmpty() &&
                                key.compare(m_personalActiveOrigin, Qt::CaseInsensitive) == 0;
        m_activeNode = isPersonal ? QStringLiteral("Personal")
                                  : formatHostForDisplay(key.isEmpty() ? originRoot : key, false);
        m_activeRouteKind = isPersonal ? QStringLiteral("personal") : QStringLiteral("cluster");
        if (!key.isEmpty()) {
            MirrorHealthStat& st = m_mirrorHealth[key];
            st.ewmaMbps = st.ewmaMbps > 0.05 ? (st.ewmaMbps * 0.55 + mbps * 0.45) : mbps;
            st.consecutiveFailures = 0;
            st.healthy = true;
            st.lastActiveMs = nowMs;
        }
        double aggMbps = 0.0;
        int activeCount = 0;
        for (auto it = m_mirrorHealth.constBegin(); it != m_mirrorHealth.constEnd(); ++it) {
            if (it.value().inflightChunks > 0 || (it.value().lastActiveMs > 0 && (nowMs - it.value().lastActiveMs) <= 4500)) {
                if (it.value().ewmaMbps > 0.05) {
                    aggMbps += it.value().ewmaMbps;
                }
                ++activeCount;
            }
        }
        if (activeCount > 1 && aggMbps > mbps) {
            m_throughputMbps = m_throughputMbps > 0.01 ? (m_throughputMbps * 0.45 + aggMbps * 0.55) : aggMbps;
        } else {
            m_throughputMbps = m_throughputMbps > 0.01 ? (m_throughputMbps * 0.45 + mbps * 0.55) : mbps;
        }
        recomputeActiveNodesLocked();
    }
    QMetaObject::invokeMethod(this, &LocalFailoverProxy::telemetryChanged, Qt::QueuedConnection);
}

#include "LocalFailoverProxy.moc"
