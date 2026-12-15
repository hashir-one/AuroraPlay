#include "core/LocalFailoverProxy.hpp"

#include <QElapsedTimer>
#include <QFile>
#include <QFileInfo>
#include <QHostAddress>
#include <QMimeDatabase>
#include <QNetworkReply>
#include <QNetworkRequest>
#include <QPointer>
#include <QRegularExpression>
#include <QTcpSocket>
#include <QUuid>

LocalFailoverProxy::LocalFailoverProxy(QObject* parent) : QObject(parent) {
    m_nam.setTransferTimeout(25000);
    connect(&m_server, &QTcpServer::newConnection, this, &LocalFailoverProxy::onNewConnection);
}

LocalFailoverProxy::~LocalFailoverProxy() {
    stop();
}

bool LocalFailoverProxy::start() {
    if (m_server.isListening()) return true;
    const bool ok = m_server.listen(QHostAddress::LocalHost, 0);
    if (ok) emit proxyStarted();
    return ok;
}

void LocalFailoverProxy::stop() {
    if (m_server.isListening()) {
        m_server.close();
    }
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
    {
        QMutexLocker lk(&m_mu);
        allMirrors = m_mirrorRoots;
    }
    for (const QString& ex : extras) {
        if (!allMirrors.contains(ex.trimmed(), Qt::CaseInsensitive) && !ex.trimmed().isEmpty()) {
            allMirrors.append(ex.trimmed());
        }
    }

    if (!allMirrors.isEmpty()) {
        const int n = allMirrors.size();
        const int off = ((m_preferredMirrorOffset % n) + n) % n;
        for (int i = 0; i < n; ++i) {
            const QString& root = allMirrors.at((off + i) % n);
            addClean(rewriteUrlToMirror(primaryUrl, root));
        }
    }
    addClean(primaryUrl);
    return ordered;
}

QString LocalFailoverProxy::registerStream(const QString& streamUrl, const QStringList& extraMirrors, const QString& fileNameHint) {
    if (!m_server.isListening()) start();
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
    if (!m_server.isListening()) start();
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

QString LocalFailoverProxy::switchToNextMirror() {
    QMutexLocker lk(&m_mu);
    if (m_mirrorRoots.isEmpty()) return m_activeNode;
    m_preferredMirrorOffset = (m_preferredMirrorOffset + 1) % m_mirrorRoots.size();
    m_activeNode = QUrl(m_mirrorRoots.at(m_preferredMirrorOffset)).host();
    emit telemetryChanged();
    return m_activeNode;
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
    if (sStr.isEmpty()) return false; // suffix range uncommon in video seek; let upstream handle or full stream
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

void LocalFailoverProxy::onNewConnection() {
    while (m_server.hasPendingConnections()) {
        QTcpSocket* sock = m_server.nextPendingConnection();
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

void LocalFailoverProxy::handleClientRequest(QTcpSocket* socket, const QByteArray& rawRequest) {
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
    if (parts.size() < 2) {
        socket->write("HTTP/1.1 404 Not Found\r\nConnection: close\r\n\r\n");
        socket->disconnectFromHost();
        return;
    }
    const QString routeType = parts.at(0);
    const QString key = parts.at(1);

    StreamEntry entry;
    bool found = false;
    {
        QMutexLocker lk(&m_mu);
        if (m_entries.contains(key)) {
            entry = m_entries.value(key);
            found = true;
        }
    }
    if (!found) {
        socket->write("HTTP/1.1 404 Not Found\r\nConnection: close\r\n\r\n");
        socket->disconnectFromHost();
        return;
    }

    if (routeType == QStringLiteral("offline") && entry.isOffline) {
        serveOfflineFile(socket, method, rangeHdr, entry);
        return;
    }

    // Refresh candidate list so newly switched mirrors apply immediately on fresh requests/seeks
    const QStringList candidates = buildCandidateUrls(entry.originalUrl, {});
    qint64 startOff = 0;
    qint64 endOff = -1;
    bool hasEnd = false;
    parseHttpRange(rangeHdr, &startOff, &endOff, &hasEnd);
    proxyUpstreamStream(socket, method, rangeHdr, candidates, 0, startOff, endOff, hasEnd, false, 0, -1);
}

void LocalFailoverProxy::serveOfflineFile(QTcpSocket* socket, const QString& method, const QString& rangeHdr, const StreamEntry& entry) {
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
    if (parseHttpRange(rangeHdr, &start, &end, &hasEnd)) {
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

void LocalFailoverProxy::proxyUpstreamStream(QTcpSocket* socket, const QString& method, const QString& rangeHdr,
                                               const QStringList& candidates, int candidateIdx,
                                               qint64 startOffset, qint64 endOffset, bool hasEnd,
                                               bool headersSent, qint64 bytesForwarded, qint64 expectedRemaining) {
    if (!socket || socket->state() != QAbstractSocket::ConnectedState || candidateIdx >= candidates.size()) {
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

    QNetworkReply* reply = (method == QStringLiteral("HEAD")) ? m_nam.head(req) : m_nam.get(req);
    reply->setReadBufferSize(1024 * 1024);

    QPointer<QTcpSocket> sockGuard(socket);
    auto* localHdrSent = new bool(headersSent);
    auto* localFwd = new qint64(bytesForwarded);
    auto* localExpect = new qint64(expectedRemaining);
    auto* switched = new bool(false);
    auto* speedClock = new QElapsedTimer();
    speedClock->start();
    auto* speedBytes = new qint64(0);

    connect(socket, &QTcpSocket::disconnected, reply, [reply]() {
        if (reply->isRunning()) reply->abort();
    });

    connect(reply, &QNetworkReply::metaDataChanged, this, [=]() {
        if (*switched || !sockGuard || sockGuard->state() != QAbstractSocket::ConnectedState) return;
        const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        if (code >= 400 || code == 0) {
            return;
        }
        if (*localExpect < 0) {
            const QVariant clVar = reply->header(QNetworkRequest::ContentLengthHeader);
            if (clVar.isValid() && clVar.toLongLong() > 0) {
                *localExpect = clVar.toLongLong();
            }
        }
        if (!*localHdrSent) {
            *localHdrSent = true;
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

    connect(reply, &QNetworkReply::readyRead, this, [=]() {
        if (*switched || !sockGuard || sockGuard->state() != QAbstractSocket::ConnectedState) {
            reply->readAll();
            return;
        }
        const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        if (code >= 400) {
            reply->readAll();
            return;
        }
        const QByteArray chunk = reply->readAll();
        if (!chunk.isEmpty()) {
            if (!*localHdrSent) {
                *localHdrSent = true;
                sockGuard->write("HTTP/1.1 200 OK\r\nAccept-Ranges: bytes\r\nConnection: close\r\n\r\n");
            }
            sockGuard->write(chunk);
            *localFwd += chunk.size();
            if (*localExpect > 0) *localExpect -= chunk.size();
            *speedBytes += chunk.size();
            if (speedClock->elapsed() >= 900) {
                recordTelemetry(hostLabel, *speedBytes, speedClock->elapsed());
                *speedBytes = 0;
                speedClock->restart();
            }
        }
    });

    connect(reply, &QNetworkReply::finished, this, [=]() {
        if (!*switched && sockGuard && sockGuard->state() == QAbstractSocket::ConnectedState) {
            const int preCode = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (preCode < 400) {
                const QByteArray tail = reply->readAll();
                if (!tail.isEmpty()) {
                    if (!*localHdrSent) {
                        *localHdrSent = true;
                        sockGuard->write("HTTP/1.1 200 OK\r\nAccept-Ranges: bytes\r\nConnection: close\r\n\r\n");
                    }
                    sockGuard->write(tail);
                    *localFwd += tail.size();
                    if (*localExpect > 0) *localExpect -= tail.size();
                    *speedBytes += tail.size();
                }
            }
        }
        const int code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const bool clientGone = !sockGuard || sockGuard->state() != QAbstractSocket::ConnectedState;
        const bool badStatus = code >= 400 || reply->error() != QNetworkReply::NoError;
        const bool truncated = (*localExpect > 0);
        const bool needRetry = !clientGone && (badStatus || truncated) && (candidateIdx + 1 < candidates.size()) && (method != QStringLiteral("HEAD"));

        const bool sentHdr = *localHdrSent;
        const qint64 fwd = *localFwd;
        const qint64 rem = *localExpect;
        const qint64 sb = *speedBytes;
        const qint64 el = speedClock->elapsed();

        delete localHdrSent;
        delete localFwd;
        delete localExpect;
        delete switched;
        delete speedClock;
        delete speedBytes;
        reply->deleteLater();

        if (!badStatus && sb > 0 && el > 0) {
            recordTelemetry(hostLabel, sb, el);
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

void LocalFailoverProxy::recordTelemetry(const QString& host, qint64 deltaBytes, qint64 elapsedMs) {
    if (elapsedMs <= 0) return;
    const double mbps = (static_cast<double>(deltaBytes) * 8.0) / (static_cast<double>(elapsedMs) * 1000.0);
    m_activeNode = host;
    m_throughputMbps = m_throughputMbps > 0.01 ? (m_throughputMbps * 0.45 + mbps * 0.55) : mbps;
    emit telemetryChanged();
}
