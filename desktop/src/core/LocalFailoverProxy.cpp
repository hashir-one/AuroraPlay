#include "core/LocalFailoverProxy.hpp"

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
#include <QTcpServer>
#include <QTcpSocket>
#include <QUuid>
#include <memory>

class ProxyServerWorker : public QObject {
    Q_OBJECT
public:
    explicit ProxyServerWorker(LocalFailoverProxy* owner) : m_owner(owner) {}

public slots:
    int startListening() {
        if (!m_nam) {
            m_nam = new QNetworkAccessManager(this);
            // 9s transfer stall timeout fails over smoothly instead of hanging 25s on a dead mirror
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
    }

signals:
    void telemetrySampled(const QString& host, qint64 deltaBytes, qint64 elapsedMs);

private slots:
    void onNewConnection() {
        if (!m_server) return;
        while (m_server->hasPendingConnections()) {
            QTcpSocket* sock = m_server->nextPendingConnection();
            if (!sock) continue;
            auto* buf = new QByteArray();
            connect(sock, &QTcpSocket::disconnected, sock, &QObject::deleteLater);
            connect(sock, &QTcpSocket::readyRead, this, [this, sock, buf]() {
                buf->append(sock->readAll());
                const int hdrEnd = buf->indexOf("\r\n\r\n");
                if (hdrEnd < 0) {
                    if (buf->size() > 65536) sock->close();
                    return;
                }
                const QByteArray raw = buf->left(hdrEnd);
                buf->clear();
                handleClientRequest(sock, raw);
            });
            connect(sock, &QObject::destroyed, [buf]() { delete buf; });
        }
    }

private:
    struct UpstreamRelayState {
        bool switched = false;
        bool headersSent = false;
        qint64 forwarded = 0;
        qint64 expectedRemaining = -1;
        qint64 speedBytes = 0;
        QElapsedTimer speedClock;
    };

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

        const QStringList candidates = m_owner->buildCandidateUrls(entry.originalUrl, {});
        qint64 startOff = 0;
        qint64 endOff = -1;
        bool hasEnd = false;
        LocalFailoverProxy::parseHttpRange(rangeHdr, &startOff, &endOff, &hasEnd);
        proxyUpstreamStream(socket, method, rangeHdr, candidates, 0, startOff, endOff, hasEnd, false, 0, -1);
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
        auto* remaining = new qint64(len);
        auto pumpNext = [socket, file, remaining]() {
            while (socket->bytesToWrite() < 512 * 1024 && *remaining > 0) {
                const qint64 chunkSz = qMin<qint64>(128 * 1024, *remaining);
                const QByteArray chunk = file->read(chunkSz);
                if (chunk.isEmpty()) break;
                *remaining -= chunk.size();
                socket->write(chunk);
            }
            if (*remaining <= 0) {
                socket->disconnectFromHost();
            }
        };
        connect(socket, &QTcpSocket::bytesWritten, file, pumpNext);
        connect(socket, &QObject::destroyed, [remaining]() { delete remaining; });
        pumpNext();
    }

    void proxyUpstreamStream(QTcpSocket* socket, const QString& method, const QString& rangeHdr,
                             const QStringList& candidates, int candidateIdx,
                             qint64 startOffset, qint64 endOffset, bool hasEnd,
                             bool headersSent, qint64 bytesForwarded, qint64 expectedRemaining) {
        if (!socket || socket->state() != QAbstractSocket::ConnectedState || candidateIdx >= candidates.size() || !m_nam) {
            if (socket) {
                if (!headersSent) {
                    socket->write("HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n");
                }
                socket->disconnectFromHost();
            }
            return;
        }

        const QString targetUrl = candidates.at(candidateIdx);
        const QString hostLabel = QUrl(targetUrl).host();
        QNetworkRequest req{QUrl(targetUrl)};
        req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
        req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));

        if (!rangeHdr.isEmpty() || bytesForwarded > 0) {
            const qint64 effStart = startOffset + bytesForwarded;
            const QString rVal = (hasEnd && endOffset >= effStart)
                                     ? QStringLiteral("bytes=%1-%2").arg(effStart).arg(endOffset)
                                     : QStringLiteral("bytes=%1-").arg(effStart);
            req.setRawHeader("Range", rVal.toUtf8());
        }

        QNetworkReply* reply = (method == QStringLiteral("HEAD")) ? m_nam->head(req) : m_nam->get(req);
        // Bounds upstream buffering cleanly alongside socket bytesToWrite backpressure
        reply->setReadBufferSize(2 * 1024 * 1024);

        QPointer<QTcpSocket> sockGuard(socket);
        auto st = std::make_shared<UpstreamRelayState>();
        st->headersSent = headersSent;
        st->forwarded = bytesForwarded;
        st->expectedRemaining = expectedRemaining;
        st->speedClock.start();

        connect(socket, &QTcpSocket::disconnected, reply, [reply]() {
            if (reply->isRunning()) reply->abort();
        });

        connect(reply, &QNetworkReply::metaDataChanged, this, [reply, sockGuard, st]() {
            if (st->switched || !sockGuard || sockGuard->state() != QAbstractSocket::ConnectedState) return;
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code >= 400 || code == 0) {
                return;
            }
            if (st->expectedRemaining < 0) {
                const QVariant clVar = reply->header(QNetworkRequest::ContentLengthHeader);
                if (clVar.isValid() && clVar.toLongLong() > 0) {
                    st->expectedRemaining = clVar.toLongLong();
                }
            }
            if (!st->headersSent) {
                st->headersSent = true;
                QByteArray hdr;
                hdr += (code == 206) ? "HTTP/1.1 206 Partial Content\r\n" : "HTTP/1.1 200 OK\r\n";
                if (reply->hasRawHeader("Content-Type")) {
                    hdr += "Content-Type: " + reply->rawHeader("Content-Type") + "\r\n";
                } else {
                    hdr += "Content-Type: application/octet-stream\r\n";
                }
                if (reply->hasRawHeader("Accept-Ranges")) {
                    hdr += "Accept-Ranges: " + reply->rawHeader("Accept-Ranges") + "\r\n";
                } else {
                    hdr += "Accept-Ranges: bytes\r\n";
                }
                if (reply->hasRawHeader("Content-Range")) {
                    hdr += "Content-Range: " + reply->rawHeader("Content-Range") + "\r\n";
                }
                if (reply->hasRawHeader("Content-Length")) {
                    hdr += "Content-Length: " + reply->rawHeader("Content-Length") + "\r\n";
                }
                hdr += "Connection: close\r\n\r\n";
                sockGuard->write(hdr);
            }
        });

        auto pumpUpstream = [this, reply, sockGuard, st, hostLabel]() {
            if (st->switched || !sockGuard || sockGuard->state() != QAbstractSocket::ConnectedState) {
                reply->readAll();
                return;
            }
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (code >= 400) {
                reply->readAll();
                return;
            }
            while (sockGuard->bytesToWrite() < 1024 * 1024 && reply->bytesAvailable() > 0) {
                const qint64 chunkSz = qMin<qint64>(256 * 1024, reply->bytesAvailable());
                const QByteArray chunk = reply->read(chunkSz);
                if (chunk.isEmpty()) break;
                if (!st->headersSent) {
                    st->headersSent = true;
                    sockGuard->write("HTTP/1.1 200 OK\r\nAccept-Ranges: bytes\r\nConnection: close\r\n\r\n");
                }
                sockGuard->write(chunk);
                st->forwarded += chunk.size();
                if (st->expectedRemaining > 0) st->expectedRemaining -= chunk.size();
                st->speedBytes += chunk.size();
            }
            if (st->speedBytes > 0 && st->speedClock.elapsed() >= 1200) {
                emit telemetrySampled(hostLabel, st->speedBytes, st->speedClock.elapsed());
                st->speedBytes = 0;
                st->speedClock.restart();
            }
        };

        connect(reply, &QNetworkReply::readyRead, this, pumpUpstream);
        connect(socket, &QTcpSocket::bytesWritten, reply, pumpUpstream);

        connect(reply, &QNetworkReply::finished, this, [this, reply, sockGuard, st, hostLabel, method, rangeHdr, candidates, candidateIdx, startOffset, endOffset, hasEnd]() {
            if (!st->switched && sockGuard && sockGuard->state() == QAbstractSocket::ConnectedState) {
                const int preCode = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
                if (preCode < 400) {
                    const QByteArray tail = reply->readAll();
                    if (!tail.isEmpty()) {
                        if (!st->headersSent) {
                            st->headersSent = true;
                            sockGuard->write("HTTP/1.1 200 OK\r\nAccept-Ranges: bytes\r\nConnection: close\r\n\r\n");
                        }
                        sockGuard->write(tail);
                        st->forwarded += tail.size();
                        if (st->expectedRemaining > 0) st->expectedRemaining -= tail.size();
                        st->speedBytes += tail.size();
                    }
                }
            }
            const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            const bool clientGone = !sockGuard || sockGuard->state() != QAbstractSocket::ConnectedState;
            const bool badStatus = code >= 400 || reply->error() != QNetworkReply::NoError;
            const bool truncated = (st->expectedRemaining > 0);
            const bool needRetry = !clientGone && (badStatus || truncated) && (candidateIdx + 1 < candidates.size()) && (method != QStringLiteral("HEAD"));

            const bool sentHdr = st->headersSent;
            const qint64 fwd = st->forwarded;
            const qint64 rem = st->expectedRemaining;
            const qint64 sb = st->speedBytes;
            const qint64 el = st->speedClock.elapsed();
            reply->deleteLater();

            if (!badStatus && sb > 0 && el > 0) {
                emit telemetrySampled(hostLabel, sb, el);
            }
            if (clientGone) return;

            if (needRetry) {
                proxyUpstreamStream(sockGuard, method, rangeHdr, candidates, candidateIdx + 1,
                                    startOffset, endOffset, hasEnd, sentHdr, fwd, rem);
                return;
            }
            if (!sentHdr && badStatus) {
                sockGuard->write("HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n");
            }
            sockGuard->disconnectFromHost();
        });
    }

    LocalFailoverProxy* m_owner = nullptr;
    QTcpServer* m_server = nullptr;
    QNetworkAccessManager* m_nam = nullptr;
};

LocalFailoverProxy::LocalFailoverProxy(QObject* parent) : QObject(parent) {
    m_worker = new ProxyServerWorker(this);
    m_worker->moveToThread(&m_workerThread);
    connect(&m_workerThread, &QThread::finished, m_worker, &QObject::deleteLater);
    connect(m_worker, &ProxyServerWorker::telemetrySampled, this, &LocalFailoverProxy::recordTelemetry, Qt::QueuedConnection);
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
    if (m_port.load() > 0 && m_workerThread.isRunning()) {
        QMetaObject::invokeMethod(m_worker, "stopListening", Qt::BlockingQueuedConnection);
        m_port.store(0);
    }
}

QString LocalFailoverProxy::activeNode() const {
    QMutexLocker lk(&m_mu);
    return m_activeNode;
}

double LocalFailoverProxy::throughputMbps() const {
    QMutexLocker lk(&m_mu);
    return m_throughputMbps;
}

void LocalFailoverProxy::setMirrorNodes(const QStringList& tier1, const QStringList& overflow, const QStringList& fallbackMirrors) {
    QMutexLocker lk(&m_mu);
    m_mirrorRoots.clear();
    auto appendUnique = [this](const QStringList& list) {
        for (const QString& raw : list) {
            QString u = raw.trimmed();
            while (u.endsWith('/')) u.chop(1);
            if (!u.isEmpty() && !m_mirrorRoots.contains(u, Qt::CaseInsensitive)) {
                m_mirrorRoots.append(u);
            }
        }
    };
    appendUnique(tier1);
    appendUnique(overflow);
    appendUnique(fallbackMirrors);
    if (!m_mirrorRoots.isEmpty()) {
        m_activeNode = QUrl(m_mirrorRoots.first()).host();
        lk.unlock();
        emit telemetryChanged();
    }
}

QStringList LocalFailoverProxy::allMirrorRoots() const {
    QMutexLocker lk(&m_mu);
    return m_mirrorRoots;
}

QString LocalFailoverProxy::rewriteUrlToMirror(const QString& originalUrl, const QString& mirrorBaseUrl) {
    const QUrl orig(originalUrl.trimmed());
    const QUrl mir(mirrorBaseUrl.trimmed());
    if (!orig.isValid() || !mir.isValid() || mir.host().isEmpty()) {
        return originalUrl;
    }
    const QString path = orig.path();
    // Only rewrite internal AuroraPlay worker paths (/stream/..., /dl/..., /live/...)
    if (!path.startsWith(QStringLiteral("/stream/")) && !path.startsWith(QStringLiteral("/dl/"))) {
        return originalUrl;
    }
    QUrl out = orig;
    out.setScheme(mir.scheme());
    out.setHost(mir.host());
    out.setPort(mir.port());
    return out.toString();
}

QStringList LocalFailoverProxy::buildCandidateUrls(const QString& primaryUrl, const QStringList& extras) const {
    QStringList ordered;
    auto addClean = [&ordered](const QString& u) {
        const QString c = u.trimmed();
        if (!c.isEmpty() && !ordered.contains(c)) ordered.append(c);
    };

    QStringList allMirrors;
    int offset = 0;
    {
        QMutexLocker lk(&m_mu);
        allMirrors = m_mirrorRoots;
        offset = m_preferredMirrorOffset;
    }
    for (const QString& ex : extras) {
        if (!allMirrors.contains(ex.trimmed(), Qt::CaseInsensitive) && !ex.trimmed().isEmpty()) {
            allMirrors.append(ex.trimmed());
        }
    }

    if (!allMirrors.isEmpty()) {
        const int n = allMirrors.size();
        const int off = ((offset % n) + n) % n;
        for (int i = 0; i < n; ++i) {
            const QString& root = allMirrors.at((off + i) % n);
            addClean(rewriteUrlToMirror(primaryUrl, root));
        }
    }
    addClean(primaryUrl);
    return ordered;
}

QString LocalFailoverProxy::registerStream(const QString& streamUrl, const QStringList& extraMirrors, const QString& fileNameHint) {
    if (m_port.load() <= 0) start();
    const QString key = QUuid::createUuid().toString(QUuid::WithoutBraces);
    StreamEntry entry;
    entry.originalUrl = streamUrl.trimmed();
    entry.candidateUrls = buildCandidateUrls(entry.originalUrl, extraMirrors);
    entry.fileName = fileNameHint.trimmed().isEmpty() ? QStringLiteral("stream.mkv") : fileNameHint.trimmed();
    {
        QMutexLocker lk(&m_mu);
        if (m_entries.size() > 256) m_entries.clear();
        m_entries.insert(key, entry);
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

QString LocalFailoverProxy::switchToNextMirror() {
    QString active;
    {
        QMutexLocker lk(&m_mu);
        if (m_mirrorRoots.isEmpty()) return m_activeNode;
        m_preferredMirrorOffset = (m_preferredMirrorOffset + 1) % m_mirrorRoots.size();
        m_activeNode = QUrl(m_mirrorRoots.at(m_preferredMirrorOffset)).host();
        active = m_activeNode;
    }
    emit telemetryChanged();
    return active;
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

void LocalFailoverProxy::recordTelemetry(const QString& host, qint64 deltaBytes, qint64 elapsedMs) {
    if (elapsedMs <= 0) return;
    const double mbps = (static_cast<double>(deltaBytes) * 8.0) / (static_cast<double>(elapsedMs) * 1000.0);
    {
        QMutexLocker lk(&m_mu);
        m_activeNode = host;
        m_throughputMbps = m_throughputMbps > 0.01 ? (m_throughputMbps * 0.45 + mbps * 0.55) : mbps;
    }
    emit telemetryChanged();
}

#include "LocalFailoverProxy.moc"
