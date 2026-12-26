#pragma once

#include "core/PlaylistImportParser.hpp"

#include <QNetworkAccessManager>
#include <QObject>
#include <QPointer>
#include <QString>
#include <QVariantList>
#include <functional>

class AppConfigStore;
class QTcpServer;

class SpotifyClient : public QObject {
    Q_OBJECT
public:
    static constexpr quint16 kDefaultCallbackPort = 43821;

    explicit SpotifyClient(AppConfigStore* config, QObject* parent = nullptr);
    ~SpotifyClient() override;

    bool hasApiCredentials() const;
    bool hasUserOAuthToken() const;
    QString clientId() const;
    QString redirectUri() const;
    QString pendingPlaylistId() const { return m_pendingPlaylistId; }

    void setEndpointsForTest(const QString& apiBase, const QString& accountsBase, const QString& embedBase);

    // Zero-login public fetch FIRST when no token is active; emits credentialsRequired() only on failure!
    void fetchPlaylist(const QString& playlistId, bool forceApi = false);
    void fetchUserPlaylists();
    void fetchLikedSongs();

    void startPkceLogin(const QString& clientId);
    void saveClientCredentialsAndRetry(const QString& clientId, const QString& clientSecret);
    void disconnectAndClear(bool keepClientId = false);

signals:
    void authStateChanged();
    void credentialsRequired(const QString& playlistId, const QString& reason);
    void playlistFetched(const QString& playlistId, const QString& playlistName,
                         const QList<ImportedTrackRequest>& tracks, bool truncatedAt100);
    void userPlaylistsFetched(const QVariantList& playlists);
    void errorOccurred(const QString& message);

private:
    void fetchPlaylistViaEmbed(const QString& playlistId);
    void fetchPlaylistViaApi(const QString& playlistId);
    void fetchPlaylistMetaThenItems(const QString& playlistId, const QString& accessToken);
    void fetchPlaylistItemsPage(const QString& playlistId, const QString& playlistName,
                                const QString& accessToken, int offset,
                                QList<ImportedTrackRequest> accum);
    void fetchUserPlaylistsPage(const QString& accessToken, int offset, QVariantList accum);
    void fetchLikedSongsPage(const QString& accessToken, int offset, QList<ImportedTrackRequest> accum);

    void ensureValidToken(std::function<void(const QString& token)> onReady,
                          std::function<void(const QString& err)> onError);
    void exchangePkceCode(const QString& code);
    void stopLoopbackServer();
    static QList<ImportedTrackRequest> parseApiPlaylistItemsJson(const QByteArray& jsonBytes, bool* hasMoreOut,
                                                                 int* nextOffsetOut);
    static QList<ImportedTrackRequest> parseApiSavedTracksJson(const QByteArray& jsonBytes, bool* hasMoreOut,
                                                               int* nextOffsetOut);

    AppConfigStore* m_config = nullptr;
    QNetworkAccessManager m_nam;
    QPointer<QTcpServer> m_callbackServer;

    QString m_apiBase = QStringLiteral("https://api.spotify.com/v1");
    QString m_accountsBase = QStringLiteral("https://accounts.spotify.com");
    QString m_embedBase = QStringLiteral("https://open.spotify.com");

    QString m_pkceVerifier;
    QString m_pkceState;
    QString m_pkceClientId;
    quint16 m_activePort = kDefaultCallbackPort;
    QString m_pendingPlaylistId;
    bool m_pendingRetryAfterAuth = false;
};
