#pragma once

#include <QJsonObject>
#include <QJsonValue>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QObject>
#include <QPointer>
#include <QVariantList>
#include <QVariantMap>
#include <functional>

class AppConfigStore;

class AuroraApiClient : public QObject {
    Q_OBJECT
public:
    explicit AuroraApiClient(AppConfigStore* config, QObject* parent = nullptr);

    Q_INVOKABLE void fetchServerInfo(const QString& serverUrlOverride = QString());
    Q_INVOKABLE void login(const QString& username, const QString& password);
    Q_INVOKABLE void registerAccount(const QString& username, const QString& password, const QString& displayName);
    Q_INVOKABLE void triggerSync(bool full = false);

    Q_INVOKABLE void fetchHome();
    Q_INVOKABLE void searchCatalog(const QString& query, const QString& mediaType = QString(), const QString& genre = QString(), int limit = 60, int offset = 0);
    Q_INVOKABLE void quickSearchCatalog(const QString& query, int limit = 24);
    Q_INVOKABLE void fetchTitleDetail(qint64 titleId);

    Q_INVOKABLE void saveProgress(qint64 titleId, int msgId, qint64 positionMs, qint64 durationMs);
    Q_INVOKABLE void deleteProgress(qint64 titleId);
    Q_INVOKABLE void setWatchlist(qint64 titleId, bool add);

    Q_INVOKABLE void fetchProfiles();
    Q_INVOKABLE void createProfile(const QString& name, const QString& avatarId, const QString& pin, bool isKids);
    Q_INVOKABLE void updateProfile(int profileId, const QString& name, const QString& avatarId, const QString& pin, bool clearPin, bool isKids);
    Q_INVOKABLE void deleteProfile(int profileId);
    Q_INVOKABLE void verifyProfilePin(int profileId, const QString& pin);
    Q_INVOKABLE void changePassword(const QString& currentPassword, const QString& newPassword);

    Q_INVOKABLE void fetchLiveFilters();
    Q_INVOKABLE void fetchLiveChannels(const QString& category, const QString& country, const QString& query, bool favoritesOnly, bool hideGeo = true, int limit = 60, int offset = 0);
    Q_INVOKABLE void fetchLiveEpg(const QString& channelId);
    Q_INVOKABLE void setLiveFavorite(const QString& channelId, bool add);
    void setBaseUrlOverrideForTest(const QString& url) { m_baseUrlOverride = url.trimmed(); }

    static QString formatHttpFailure(int status, const QString& reasonPhrase, const QUrl& requestUrl, int networkErrorCode, const QString& qtErrorString, const QByteArray& body);
    static QVariantMap normalizeTitleMap(const QVariantMap& raw, const QString& baseUrl);
    static QVariantMap parseHomeResponse(const QByteArray& rawJson, const QString& baseUrl, QString* errOut = nullptr);
    static QVariantMap parseDetailResponse(const QByteArray& rawJson, const QString& baseUrl, QString* errOut = nullptr);

signals:
    void serverInfoReceived(const QVariantMap& info, const QString& error);
    void authSucceeded(const QVariantMap& session);
    void authFailed(const QString& error);
    void syncCompleted(int indexed, int duplicates, const QString& error);

    void homeReceived(const QVariantMap& homeData, const QString& error);
    void catalogReceived(const QVariantList& items, int total, int offset, const QString& error);
    void quickSearchReceived(const QVariantList& items, int total, const QString& error);
    void titleDetailReceived(qint64 titleId, const QVariantMap& detail, const QString& error);

    void watchlistUpdated(qint64 titleId, bool inMyList, const QString& error);
    void progressDeleted(qint64 titleId, const QString& error);

    void profilesReceived(const QVariantList& profiles, bool canChangePassword, const QString& error);
    void profileMutated(const QVariantMap& profile, const QString& error);
    void profileDeleted(int profileId, const QString& error);
    void profilePinVerified(int profileId, bool ok, const QString& error);
    void passwordChanged(bool ok, const QString& error);

    void liveFiltersReceived(const QVariantMap& filters, const QString& error);
    void liveChannelsReceived(const QVariantList& channels, int total, int offset, bool hasMore, bool enabled, const QString& error);
    void liveEpgReceived(const QString& channelId, const QVariantMap& epgData, const QString& error);
    void liveFavoriteUpdated(const QString& channelId, bool isFavorite, const QString& error);

public:
    using MusicJsonCallback = std::function<void(const QVariant& data, const QString& error)>;

    QString currentBaseUrl() const;
    QString buildMusicStreamUrl(const QString& songId, const QString& rawProxyUrl = QString()) const;
    QNetworkReply* requestMusicJson(const QByteArray& method,
                                    const QString& pathAndQuery,
                                    const QJsonValue& jsonBody = QJsonValue(),
                                    quint64* seqTracker = nullptr,
                                    MusicJsonCallback cb = nullptr,
                                    QObject* receiver = nullptr);
    QNetworkReply* getMusicFile(const QString& urlOrPath);
    void prefetchRange(const QString& urlOrPath, qint64 maxBytes = 524288);
    QNetworkReply* openEventStream(const QString& pathAndQuery);

private:
    QNetworkRequest makeRequest(const QString& urlOverrideOrPath, bool withAuth = true) const;
    static QString extractError(const QByteArray& body, QNetworkReply* reply);
    static QString resolveAbsoluteUrl(const QString& baseUrl, const QString& maybeRelative);

    AppConfigStore* m_config = nullptr;
    QNetworkAccessManager m_nam;
    quint64 m_catalogReqSeq = 0;
    quint64 m_quickSearchReqSeq = 0;
    quint64 m_detailReqSeq = 0;
    quint64 m_liveReqSeq = 0;
    QPointer<QNetworkReply> m_activeCatalogReply;
    QPointer<QNetworkReply> m_activeQuickSearchReply;
    QPointer<QNetworkReply> m_activeDetailReply;
    QString m_baseUrlOverride;
};
