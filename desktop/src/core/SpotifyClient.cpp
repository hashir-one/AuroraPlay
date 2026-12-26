#include "core/SpotifyClient.hpp"

#include "core/AppConfigStore.hpp"

#include <QCryptographicHash>
#include <QDateTime>
#include <QDesktopServices>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkReply>
#include <QNetworkRequest>
#include <QRandomGenerator>
#include <QTcpServer>
#include <QTcpSocket>
#include <QUrl>
#include <QUrlQuery>

namespace {

constexpr int kMaxImportedTracks = 1500;

QString randomBase64Url(int numBytes) {
    QByteArray raw(numBytes, '\0');
    for (int i = 0; i < numBytes; ++i) {
        raw[i] = static_cast<char>(QRandomGenerator::system()->generate() & 0xFFu);
    }
    return QString::fromLatin1(raw.toBase64(QByteArray::Base64UrlEncoding | QByteArray::OmitTrailingEquals));
}

QString sha256Base64Url(const QString& input) {
    const QByteArray digest = QCryptographicHash::hash(input.toLatin1(), QCryptographicHash::Sha256);
    return QString::fromLatin1(digest.toBase64(QByteArray::Base64UrlEncoding | QByteArray::OmitTrailingEquals));
}

ImportedTrackRequest trackObjToRequest(const QJsonObject& trackObj) {
    ImportedTrackRequest req;
    const QString name = trackObj.value(QStringLiteral("name")).toString().trimmed();
    if (name.isEmpty()) return req;

    req.title = name;
    QStringList artists;
    const QJsonArray artArr = trackObj.value(QStringLiteral("artists")).toArray();
    for (const QJsonValue& av : artArr) {
        const QString an = av.toObject().value(QStringLiteral("name")).toString().trimmed();
        if (!an.isEmpty()) artists.append(an);
    }
    req.artist = artists.join(QStringLiteral(", "));
    const QJsonObject albumObj = trackObj.value(QStringLiteral("album")).toObject();
    req.album = albumObj.value(QStringLiteral("name")).toString().trimmed();
    req.year = albumObj.value(QStringLiteral("release_date")).toString().trimmed().left(4);
    req.durationSec = qRound(trackObj.value(QStringLiteral("duration_ms")).toDouble() / 1000.0);
    req.spotifyId = trackObj.value(QStringLiteral("id")).toString().trimmed();
    req.rawLine = req.artist.isEmpty() ? req.title : (req.artist + QStringLiteral(" - ") + req.title);
    return req;
}

} // namespace

SpotifyClient::SpotifyClient(AppConfigStore* config, QObject* parent)
    : QObject(parent),
      m_config(config) {}

SpotifyClient::~SpotifyClient() {
    stopLoopbackServer();
}

bool SpotifyClient::hasApiCredentials() const {
    if (!m_config) return false;
    if (!m_config->spotifyAccessToken().isEmpty()) return true;
    if (!m_config->spotifyRefreshToken().isEmpty() && !m_config->spotifyClientId().isEmpty()) return true;
    if (!m_config->spotifyClientId().isEmpty() && !m_config->spotifyClientSecret().isEmpty()) return true;
    return false;
}

bool SpotifyClient::hasUserOAuthToken() const {
    if (!m_config) return false;
    return !m_config->spotifyRefreshToken().isEmpty() ||
           (!m_config->spotifyAccessToken().isEmpty() && m_config->spotifyClientSecret().isEmpty());
}

QString SpotifyClient::clientId() const {
    return m_config ? m_config->spotifyClientId() : QString();
}

QString SpotifyClient::redirectUri() const {
    return QStringLiteral("http://127.0.0.1:%1/callback").arg(m_activePort);
}

void SpotifyClient::setEndpointsForTest(const QString& apiBase, const QString& accountsBase, const QString& embedBase) {
    if (!apiBase.trimmed().isEmpty()) m_apiBase = apiBase.trimmed();
    if (!accountsBase.trimmed().isEmpty()) m_accountsBase = accountsBase.trimmed();
    if (!embedBase.trimmed().isEmpty()) m_embedBase = embedBase.trimmed();
}

void SpotifyClient::stopLoopbackServer() {
    if (m_callbackServer) {
        m_callbackServer->close();
        m_callbackServer->deleteLater();
        m_callbackServer = nullptr;
    }
}

void SpotifyClient::fetchPlaylist(const QString& playlistId, bool forceApi) {
    const QString pid = playlistId.trimmed();
    if (pid.isEmpty()) {
        emit errorOccurred(QStringLiteral("Invalid Spotify playlist URL or ID"));
        return;
    }
    m_pendingPlaylistId = pid;
    if (forceApi || hasApiCredentials()) {
        fetchPlaylistViaApi(pid);
        return;
    }
    fetchPlaylistViaEmbed(pid);
}

void SpotifyClient::fetchPlaylistViaEmbed(const QString& playlistId) {
    const QUrl url(QStringLiteral("%1/embed/playlist/%2").arg(m_embedBase, playlistId));
    QNetworkRequest req(url);
    req.setTransferTimeout(10000);
    req.setRawHeader("Accept", "text/html,application/xhtml+xml,application/json");
    req.setRawHeader("User-Agent", "AuroraPlayDesktop/1.4");

    QNetworkReply* reply = m_nam.get(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply, playlistId]() {
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QByteArray body = reply->readAll();
        const auto netErr = reply->error();
        const QString netErrStr = reply->errorString();
        reply->deleteLater();

        if (netErr != QNetworkReply::NoError || status < 200 || status >= 300) {
            QString reason;
            if (status == 403 || status == 404) {
                reason = QStringLiteral("Spotify restricted anonymous access (HTTP %1). Connect Spotify or enter credentials below.").arg(status);
            } else if (status == 429) {
                reason = QStringLiteral("Spotify rate-limited anonymous lookup (HTTP 429). Connect Spotify or import Exportify CSV.");
            } else {
                reason = QStringLiteral("Could not load playlist without sign-in (%1).").arg(netErrStr.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : netErrStr);
            }
            emit credentialsRequired(playlistId, reason);
            return;
        }

        QString playlistName;
        bool truncated = false;
        QString parseErr;
        const QList<ImportedTrackRequest> tracks =
            PlaylistImportParser::parseSpotifyEmbedDocument(body, &playlistName, &truncated, &parseErr);
        if (tracks.isEmpty()) {
            emit credentialsRequired(playlistId,
                                     parseErr.isEmpty()
                                         ? QStringLiteral("Playlist requires Spotify credentials or CSV import")
                                         : parseErr);
            return;
        }
        m_pendingPlaylistId = truncated ? playlistId : QString();
        emit playlistFetched(playlistId, playlistName, tracks, truncated);
        if (truncated) {
            emit credentialsRequired(
                playlistId,
                QStringLiteral("Loaded first 100 tracks (Spotify anonymous limit). Add Spotify credentials below or drop an Exportify CSV to import >100 songs in Parts of 100."));
        }
    });
}

void SpotifyClient::ensureValidToken(std::function<void(const QString& token)> onReady,
                                     std::function<void(const QString& err)> onError) {
    if (!m_config) {
        onError(QStringLiteral("Config unavailable"));
        return;
    }
    const qint64 now = QDateTime::currentMSecsSinceEpoch();
    if (!m_config->spotifyAccessToken().isEmpty() && m_config->spotifyExpiresAtMs() > now + 30000) {
        onReady(m_config->spotifyAccessToken());
        return;
    }

    // Try PKCE refresh token first
    if (!m_config->spotifyRefreshToken().isEmpty() && !m_config->spotifyClientId().isEmpty()) {
        QUrlQuery form;
        form.addQueryItem(QStringLiteral("grant_type"), QStringLiteral("refresh_token"));
        form.addQueryItem(QStringLiteral("refresh_token"), m_config->spotifyRefreshToken());
        form.addQueryItem(QStringLiteral("client_id"), m_config->spotifyClientId());

        QNetworkRequest req(QUrl(m_accountsBase + QStringLiteral("/api/token")));
        req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/x-www-form-urlencoded"));
        req.setTransferTimeout(12000);
        QNetworkReply* reply = m_nam.post(req, form.toString(QUrl::FullyEncoded).toUtf8());
        connect(reply, &QNetworkReply::finished, this, [this, reply, onReady, onError]() {
            const QByteArray body = reply->readAll();
            const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            reply->deleteLater();
            const QJsonObject obj = QJsonDocument::fromJson(body).object();
            const QString tok = obj.value(QStringLiteral("access_token")).toString();
            if (status >= 200 && status < 300 && !tok.isEmpty()) {
                const QString ref = obj.value(QStringLiteral("refresh_token")).toString();
                const qint64 expSec = obj.value(QStringLiteral("expires_in")).toInteger(3600);
                m_config->setSpotifyTokens(tok, ref, QDateTime::currentMSecsSinceEpoch() + expSec * 1000);
                emit authStateChanged();
                onReady(tok);
                return;
            }
            onError(QStringLiteral("Spotify session expired — reconnect to continue"));
        });
        return;
    }

    // Fallback: Client Credentials if user provided Client ID + Secret
    if (!m_config->spotifyClientId().isEmpty() && !m_config->spotifyClientSecret().isEmpty()) {
        QUrlQuery form;
        form.addQueryItem(QStringLiteral("grant_type"), QStringLiteral("client_credentials"));
        QNetworkRequest req(QUrl(m_accountsBase + QStringLiteral("/api/token")));
        req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/x-www-form-urlencoded"));
        const QByteArray basic = (m_config->spotifyClientId() + QLatin1Char(':') + m_config->spotifyClientSecret()).toUtf8().toBase64();
        req.setRawHeader("Authorization", "Basic " + basic);
        req.setTransferTimeout(12000);
        QNetworkReply* reply = m_nam.post(req, form.toString(QUrl::FullyEncoded).toUtf8());
        connect(reply, &QNetworkReply::finished, this, [this, reply, onReady, onError]() {
            const QByteArray body = reply->readAll();
            const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            reply->deleteLater();
            const QJsonObject obj = QJsonDocument::fromJson(body).object();
            const QString tok = obj.value(QStringLiteral("access_token")).toString();
            if (status >= 200 && status < 300 && !tok.isEmpty()) {
                const qint64 expSec = obj.value(QStringLiteral("expires_in")).toInteger(3600);
                m_config->setSpotifyTokens(tok, QString(), QDateTime::currentMSecsSinceEpoch() + expSec * 1000);
                emit authStateChanged();
                onReady(tok);
                return;
            }
            onError(obj.value(QStringLiteral("error_description")).toString(
                QStringLiteral("Invalid Spotify Client ID / Secret (HTTP %1)").arg(status)));
        });
        return;
    }

    onError(QStringLiteral("No Spotify credentials configured"));
}

void SpotifyClient::fetchPlaylistViaApi(const QString& playlistId) {
    ensureValidToken(
        [this, playlistId](const QString& token) {
            fetchPlaylistMetaThenItems(playlistId, token);
        },
        [this, playlistId](const QString& err) {
            emit credentialsRequired(playlistId, err);
        });
}

void SpotifyClient::fetchPlaylistMetaThenItems(const QString& playlistId, const QString& accessToken) {
    QUrl url(QStringLiteral("%1/playlists/%2").arg(m_apiBase, playlistId));
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("fields"), QStringLiteral("name,description"));
    url.setQuery(q);

    QNetworkRequest req(url);
    req.setRawHeader("Authorization", "Bearer " + accessToken.toUtf8());
    req.setTransferTimeout(12000);
    QNetworkReply* reply = m_nam.get(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply, playlistId, accessToken]() {
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QByteArray body = reply->readAll();
        reply->deleteLater();
        if (status == 401) {
            emit credentialsRequired(playlistId, QStringLiteral("Spotify token unauthorized — reconnect or update credentials."));
            return;
        }
        if (status == 403 || status == 404) {
            emit credentialsRequired(playlistId,
                                     QStringLiteral("Spotify denied playlist metadata (HTTP %1). Editorial/private playlists may require PKCE user sign-in or Exportify CSV.").arg(status));
            return;
        }
        const QString name = QJsonDocument::fromJson(body).object().value(QStringLiteral("name")).toString().trimmed();
        fetchPlaylistItemsPage(playlistId, name, accessToken, 0, {});
    });
}

QList<ImportedTrackRequest> SpotifyClient::parseApiPlaylistItemsJson(const QByteArray& jsonBytes,
                                                                     bool* hasMoreOut,
                                                                     int* nextOffsetOut) {
    if (hasMoreOut) *hasMoreOut = false;
    if (nextOffsetOut) *nextOffsetOut = 0;

    const QJsonObject obj = QJsonDocument::fromJson(jsonBytes).object();
    const QJsonArray items = obj.value(QStringLiteral("items")).toArray();
    QList<ImportedTrackRequest> out;
    out.reserve(items.size());

    for (const QJsonValue& iv : items) {
        const QJsonObject entry = iv.toObject();
        // 2026 Spotify Web API uses "item"; older schema uses "track"
        QJsonObject node = entry.value(QStringLiteral("item")).toObject();
        if (node.isEmpty()) node = entry.value(QStringLiteral("track")).toObject();
        if (node.isEmpty()) continue;
        const QString type = node.value(QStringLiteral("type")).toString();
        if (!type.isEmpty() && type != QStringLiteral("track")) continue; // skip podcast episodes
        const ImportedTrackRequest req = trackObjToRequest(node);
        if (!req.title.isEmpty()) out.append(req);
    }

    const QString nextUrl = obj.value(QStringLiteral("next")).toString();
    const int offset = obj.value(QStringLiteral("offset")).toInt(0);
    const int limit = obj.value(QStringLiteral("limit")).toInt(100);
    if (!nextUrl.isEmpty() && !items.isEmpty()) {
        if (hasMoreOut) *hasMoreOut = true;
        if (nextOffsetOut) *nextOffsetOut = offset + qMax(1, limit);
    }
    return out;
}

QList<ImportedTrackRequest> SpotifyClient::parseApiSavedTracksJson(const QByteArray& jsonBytes,
                                                                   bool* hasMoreOut,
                                                                   int* nextOffsetOut) {
    return parseApiPlaylistItemsJson(jsonBytes, hasMoreOut, nextOffsetOut);
}

void SpotifyClient::fetchPlaylistItemsPage(const QString& playlistId, const QString& playlistName,
                                           const QString& accessToken, int offset,
                                           QList<ImportedTrackRequest> accum) {
    // 2026 endpoint path: GET /v1/playlists/{id}/items
    QUrl url(QStringLiteral("%1/playlists/%2/items").arg(m_apiBase, playlistId));
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("limit"), QStringLiteral("100"));
    q.addQueryItem(QStringLiteral("offset"), QString::number(offset));
    q.addQueryItem(QStringLiteral("additional_types"), QStringLiteral("track"));
    url.setQuery(q);

    QNetworkRequest req(url);
    req.setRawHeader("Authorization", "Bearer " + accessToken.toUtf8());
    req.setTransferTimeout(15000);
    QNetworkReply* reply = m_nam.get(req);
    connect(reply, &QNetworkReply::finished, this,
            [this, reply, playlistId, playlistName, accessToken, accum = std::move(accum)]() mutable {
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QByteArray body = reply->readAll();
        reply->deleteLater();
        if (status < 200 || status >= 300) {
            if (!accum.isEmpty()) {
                emit playlistFetched(playlistId, playlistName, accum, false);
                return;
            }
            emit credentialsRequired(
                playlistId,
                QStringLiteral("Spotify API returned HTTP %1 on playlist items. Try PKCE sign-in or Exportify CSV.").arg(status));
            return;
        }
        bool hasMore = false;
        int nextOffset = 0;
        const QList<ImportedTrackRequest> page = parseApiPlaylistItemsJson(body, &hasMore, &nextOffset);
        accum.append(page);

        if (hasMore && accum.size() < kMaxImportedTracks) {
            fetchPlaylistItemsPage(playlistId, playlistName, accessToken, nextOffset, std::move(accum));
            return;
        }
        m_pendingPlaylistId.clear();
        emit playlistFetched(playlistId, playlistName, accum, false);
    });
}

void SpotifyClient::fetchUserPlaylists() {
    ensureValidToken(
        [this](const QString& token) { fetchUserPlaylistsPage(token, 0, {}); },
        [this](const QString& err) { emit errorOccurred(err); });
}

void SpotifyClient::fetchUserPlaylistsPage(const QString& accessToken, int offset, QVariantList accum) {
    QUrl url(m_apiBase + QStringLiteral("/me/playlists"));
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("limit"), QStringLiteral("50"));
    q.addQueryItem(QStringLiteral("offset"), QString::number(offset));
    url.setQuery(q);

    QNetworkRequest req(url);
    req.setRawHeader("Authorization", "Bearer " + accessToken.toUtf8());
    req.setTransferTimeout(12000);
    QNetworkReply* reply = m_nam.get(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply, accessToken, offset, accum = std::move(accum)]() mutable {
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QByteArray body = reply->readAll();
        reply->deleteLater();
        if (status < 200 || status >= 300) {
            emit errorOccurred(QStringLiteral("Failed loading Spotify playlists (HTTP %1)").arg(status));
            return;
        }
        const QJsonObject obj = QJsonDocument::fromJson(body).object();
        const QJsonArray items = obj.value(QStringLiteral("items")).toArray();
        for (const QJsonValue& iv : items) {
            const QJsonObject p = iv.toObject();
            const QString id = p.value(QStringLiteral("id")).toString();
            if (id.isEmpty()) continue;
            QVariantMap m;
            m.insert(QStringLiteral("id"), id);
            m.insert(QStringLiteral("name"), p.value(QStringLiteral("name")).toString());
            int count = p.value(QStringLiteral("items")).toObject().value(QStringLiteral("total")).toInt(-1);
            if (count < 0) count = p.value(QStringLiteral("tracks")).toObject().value(QStringLiteral("total")).toInt(0);
            m.insert(QStringLiteral("track_count"), count);
            accum.append(m);
        }
        if (!obj.value(QStringLiteral("next")).toString().isEmpty() && accum.size() < 200) {
            fetchUserPlaylistsPage(accessToken, offset + 50, std::move(accum));
            return;
        }
        emit userPlaylistsFetched(accum);
    });
}

void SpotifyClient::fetchLikedSongs() {
    ensureValidToken(
        [this](const QString& token) { fetchLikedSongsPage(token, 0, {}); },
        [this](const QString& err) { emit errorOccurred(err); });
}

void SpotifyClient::fetchLikedSongsPage(const QString& accessToken, int offset, QList<ImportedTrackRequest> accum) {
    QUrl url(m_apiBase + QStringLiteral("/me/tracks"));
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("limit"), QStringLiteral("50"));
    q.addQueryItem(QStringLiteral("offset"), QString::number(offset));
    url.setQuery(q);

    QNetworkRequest req(url);
    req.setRawHeader("Authorization", "Bearer " + accessToken.toUtf8());
    req.setTransferTimeout(15000);
    QNetworkReply* reply = m_nam.get(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply, accessToken, accum = std::move(accum)]() mutable {
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QByteArray body = reply->readAll();
        reply->deleteLater();
        if (status < 200 || status >= 300) {
            if (!accum.isEmpty()) {
                emit playlistFetched(QStringLiteral("liked"), QStringLiteral("Spotify Liked Songs"), accum, false);
                return;
            }
            emit errorOccurred(QStringLiteral("Failed loading Spotify Liked Songs (HTTP %1)").arg(status));
            return;
        }
        bool hasMore = false;
        int nextOffset = 0;
        const QList<ImportedTrackRequest> page = parseApiSavedTracksJson(body, &hasMore, &nextOffset);
        accum.append(page);
        if (hasMore && accum.size() < kMaxImportedTracks) {
            fetchLikedSongsPage(accessToken, nextOffset, std::move(accum));
            return;
        }
        emit playlistFetched(QStringLiteral("liked"), QStringLiteral("Spotify Liked Songs"), accum, false);
    });
}

void SpotifyClient::startPkceLogin(const QString& clientId) {
    const QString cid = clientId.trimmed();
    if (cid.isEmpty()) {
        emit errorOccurred(QStringLiteral("Enter your Spotify App Client ID first"));
        return;
    }
    if (m_config) {
        m_config->setSpotifyClientId(cid);
    }
    stopLoopbackServer();

    m_callbackServer = new QTcpServer(this);
    m_activePort = kDefaultCallbackPort;
    if (!m_callbackServer->listen(QHostAddress::LocalHost, m_activePort)) {
        if (!m_callbackServer->listen(QHostAddress::LocalHost, 0)) {
            stopLoopbackServer();
            emit errorOccurred(QStringLiteral("Could not open local callback listener for Spotify sign-in"));
            return;
        }
        m_activePort = m_callbackServer->serverPort();
    }

    m_pkceClientId = cid;
    m_pkceVerifier = randomBase64Url(48);
    m_pkceState = randomBase64Url(16);
    m_pendingRetryAfterAuth = !m_pendingPlaylistId.isEmpty();

    connect(m_callbackServer, &QTcpServer::newConnection, this, [this]() {
        while (m_callbackServer && m_callbackServer->hasPendingConnections()) {
            QTcpSocket* sock = m_callbackServer->nextPendingConnection();
            connect(sock, &QTcpSocket::readyRead, this, [this, sock]() {
                const QByteArray raw = sock->readAll();
                const int lineEnd = raw.indexOf("\r\n");
                const QString reqLine = QString::fromLatin1(lineEnd > 0 ? raw.left(lineEnd) : raw);
                const QStringList parts = reqLine.split(QLatin1Char(' '));
                const QUrl cbUrl(QStringLiteral("http://127.0.0.1") + parts.value(1));
                const QUrlQuery q(cbUrl);
                const QString code = q.queryItemValue(QStringLiteral("code"));
                const QString state = q.queryItemValue(QStringLiteral("state"));
                const QString err = q.queryItemValue(QStringLiteral("error"));

                const bool ok = err.isEmpty() && !code.isEmpty() && state == m_pkceState;
                const QByteArray html = ok
                    ? QByteArrayLiteral("<html><body style='font-family:sans-serif;background:#111;color:#fae39c;text-align:center;padding:60px'><h2>Spotify Connected to AuroraPlay</h2><p>You can close this tab now.</p></body></html>")
                    : QByteArrayLiteral("<html><body style='font-family:sans-serif;background:#111;color:#f87171;text-align:center;padding:60px'><h2>Spotify Sign-In Failed</h2><p>Please close this tab and try again in AuroraPlay.</p></body></html>");
                QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: text/html; charset=utf-8\r\nConnection: close\r\nContent-Length: "
                                  + QByteArray::number(html.size()) + "\r\n\r\n" + html;
                sock->write(resp);
                sock->flush();
                sock->disconnectFromHost();
                sock->deleteLater();
                stopLoopbackServer();

                if (ok) {
                    exchangePkceCode(code);
                } else {
                    emit errorOccurred(err.isEmpty() ? QStringLiteral("Spotify sign-in cancelled or state mismatch")
                                                   : QStringLiteral("Spotify sign-in error: %1").arg(err));
                }
            });
        }
    });

    QUrl authUrl(m_accountsBase + QStringLiteral("/authorize"));
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("client_id"), cid);
    q.addQueryItem(QStringLiteral("response_type"), QStringLiteral("code"));
    q.addQueryItem(QStringLiteral("redirect_uri"), redirectUri());
    q.addQueryItem(QStringLiteral("scope"), QStringLiteral("playlist-read-private playlist-read-collaborative user-library-read"));
    q.addQueryItem(QStringLiteral("code_challenge_method"), QStringLiteral("S256"));
    q.addQueryItem(QStringLiteral("code_challenge"), sha256Base64Url(m_pkceVerifier));
    q.addQueryItem(QStringLiteral("state"), m_pkceState);
    authUrl.setQuery(q);
    QDesktopServices::openUrl(authUrl);
}

void SpotifyClient::exchangePkceCode(const QString& code) {
    QUrlQuery form;
    form.addQueryItem(QStringLiteral("grant_type"), QStringLiteral("authorization_code"));
    form.addQueryItem(QStringLiteral("code"), code);
    form.addQueryItem(QStringLiteral("redirect_uri"), redirectUri());
    form.addQueryItem(QStringLiteral("client_id"), m_pkceClientId);
    form.addQueryItem(QStringLiteral("code_verifier"), m_pkceVerifier);

    QNetworkRequest req(QUrl(m_accountsBase + QStringLiteral("/api/token")));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/x-www-form-urlencoded"));
    req.setTransferTimeout(15000);
    QNetworkReply* reply = m_nam.post(req, form.toString(QUrl::FullyEncoded).toUtf8());
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = reply->readAll();
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        reply->deleteLater();
        const QJsonObject obj = QJsonDocument::fromJson(body).object();
        const QString tok = obj.value(QStringLiteral("access_token")).toString();
        if (status < 200 || status >= 300 || tok.isEmpty()) {
            emit errorOccurred(obj.value(QStringLiteral("error_description")).toString(
                QStringLiteral("Spotify token exchange failed (HTTP %1)").arg(status)));
            return;
        }
        const QString ref = obj.value(QStringLiteral("refresh_token")).toString();
        const qint64 expSec = obj.value(QStringLiteral("expires_in")).toInteger(3600);
        if (m_config) {
            m_config->setSpotifyTokens(tok, ref, QDateTime::currentMSecsSinceEpoch() + expSec * 1000);
        }
        emit authStateChanged();
        if (m_pendingRetryAfterAuth && !m_pendingPlaylistId.isEmpty()) {
            m_pendingRetryAfterAuth = false;
            fetchPlaylistViaApi(m_pendingPlaylistId);
        } else {
            fetchUserPlaylists();
        }
    });
}

void SpotifyClient::saveClientCredentialsAndRetry(const QString& clientId, const QString& clientSecret) {
    const QString cid = clientId.trimmed();
    const QString sec = clientSecret.trimmed();
    if (cid.isEmpty() || sec.isEmpty()) {
        emit errorOccurred(QStringLiteral("Enter both Spotify Client ID and Client Secret"));
        return;
    }
    if (!m_config) return;
    m_config->setSpotifyClientId(cid);
    m_config->setSpotifyClientSecret(sec);
    m_config->setSpotifyTokens(QString(), QString(), 0);
    emit authStateChanged();

    ensureValidToken(
        [this](const QString&) {
            emit authStateChanged();
            if (!m_pendingPlaylistId.isEmpty()) {
                fetchPlaylistViaApi(m_pendingPlaylistId);
            }
        },
        [this](const QString& err) {
            emit errorOccurred(err);
        });
}

void SpotifyClient::disconnectAndClear(bool keepClientId) {
    stopLoopbackServer();
    if (m_config) {
        m_config->clearSpotifyCredentials(keepClientId);
    }
    m_pendingPlaylistId.clear();
    emit authStateChanged();
}
