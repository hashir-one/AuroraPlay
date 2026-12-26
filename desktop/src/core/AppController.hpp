#pragma once

#include <QObject>
#include <QStringList>
#include <QUrl>
#include <QVariantList>
#include <QVariantMap>

#include "core/DesktopUpdater.hpp"
#include "core/DownloadManager.hpp"
#include "core/DriveController.hpp"
#include "core/LocalFailoverProxy.hpp"
#include "core/MusicController.hpp"
#include "core/PersonalChannelController.hpp"
#include "core/RealtimeSyncClient.hpp"
#include "core/VlcLauncher.hpp"

class AppConfigStore;
class AuroraApiClient;

class AppController : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool authenticated READ authenticated NOTIFY sessionChanged)
    Q_PROPERTY(bool profileSelected READ profileSelected NOTIFY sessionChanged)
    Q_PROPERTY(QString serverUrl READ serverUrl NOTIFY settingsChanged)
    Q_PROPERTY(QString username READ username NOTIFY sessionChanged)
    Q_PROPERTY(QString displayName READ displayName NOTIFY sessionChanged)
    Q_PROPERTY(QString brandName READ brandName NOTIFY settingsChanged)
    Q_PROPERTY(QString themeMode READ themeMode NOTIFY settingsChanged)
    Q_PROPERTY(bool isDark READ isDark NOTIFY settingsChanged)
    Q_PROPERTY(QString downloadDir READ downloadDir NOTIFY settingsChanged)
    Q_PROPERTY(QString playerEngine READ playerEngine NOTIFY settingsChanged)
    Q_PROPERTY(QString multiServerMode READ multiServerMode WRITE setMultiServerMode NOTIFY settingsChanged)
    Q_PROPERTY(double volume READ volume WRITE setVolume NOTIFY settingsChanged)
    Q_PROPERTY(QString prefAudioLang READ prefAudioLang WRITE setPrefAudioLang NOTIFY settingsChanged)
    Q_PROPERTY(QString prefSubtitleLang READ prefSubtitleLang WRITE setPrefSubtitleLang NOTIFY settingsChanged)

    Q_PROPERTY(bool signupEnabled READ signupEnabled NOTIFY serverInfoChanged)
    Q_PROPERTY(bool liveTvEnabled READ liveTvEnabled NOTIFY homeDataChanged)
    Q_PROPERTY(bool musicEnabled READ musicEnabled NOTIFY serverInfoChanged)
    Q_PROPERTY(int clusterWorkers READ clusterWorkers NOTIFY homeDataChanged)
    Q_PROPERTY(QStringList clusterNodes READ clusterNodes NOTIFY homeDataChanged)

    Q_PROPERTY(bool authBusy READ authBusy NOTIFY busyChanged)
    Q_PROPERTY(QString authError READ authError NOTIFY authErrorChanged)
    Q_PROPERTY(bool homeLoading READ homeLoading NOTIFY busyChanged)
    Q_PROPERTY(bool catalogLoading READ catalogLoading NOTIFY busyChanged)
    Q_PROPERTY(bool quickSearchLoading READ quickSearchLoading NOTIFY busyChanged)
    Q_PROPERTY(bool detailLoading READ detailLoading NOTIFY busyChanged)
    Q_PROPERTY(bool liveLoading READ liveLoading NOTIFY busyChanged)
    Q_PROPERTY(bool syncingCatalog READ syncingCatalog NOTIFY busyChanged)
    Q_PROPERTY(QString toastMessage READ toastMessage NOTIFY toastChanged)

    Q_PROPERTY(QVariantMap featured READ featured NOTIFY homeDataChanged)
    Q_PROPERTY(QVariantList continueWatching READ continueWatching NOTIFY homeDataChanged)
    Q_PROPERTY(QVariantList myList READ myList NOTIFY homeDataChanged)
    Q_PROPERTY(QVariantList recentlyAdded READ recentlyAdded NOTIFY homeDataChanged)
    Q_PROPERTY(QVariantList movies READ movies NOTIFY homeDataChanged)
    Q_PROPERTY(QVariantList series READ series NOTIFY homeDataChanged)
    Q_PROPERTY(QStringList genres READ genres NOTIFY homeDataChanged)

    Q_PROPERTY(QVariantList catalogItems READ catalogItems NOTIFY catalogDataChanged)
    Q_PROPERTY(int catalogTotal READ catalogTotal NOTIFY catalogDataChanged)
    Q_PROPERTY(QVariantList quickSearchItems READ quickSearchItems NOTIFY quickSearchDataChanged)
    Q_PROPERTY(int quickSearchTotal READ quickSearchTotal NOTIFY quickSearchDataChanged)
    Q_PROPERTY(QVariantMap currentDetail READ currentDetail NOTIFY detailDataChanged)

    Q_PROPERTY(QVariantList profiles READ profiles NOTIFY profilesDataChanged)
    Q_PROPERTY(QVariantMap activeProfile READ activeProfile NOTIFY sessionChanged)
    Q_PROPERTY(bool canChangePassword READ canChangePassword NOTIFY profilesDataChanged)

    Q_PROPERTY(QVariantList liveCategories READ liveCategories NOTIFY liveFiltersDataChanged)
    Q_PROPERTY(QVariantList liveCountries READ liveCountries NOTIFY liveFiltersDataChanged)
    Q_PROPERTY(QVariantList liveChannels READ liveChannels NOTIFY liveChannelsDataChanged)
    Q_PROPERTY(int liveTotal READ liveTotal NOTIFY liveChannelsDataChanged)
    Q_PROPERTY(bool liveHasMore READ liveHasMore NOTIFY liveChannelsDataChanged)
    Q_PROPERTY(QVariantMap liveEpgData READ liveEpgData NOTIFY liveEpgDataChanged)

    Q_PROPERTY(QVariantMap currentPlayback READ currentPlayback NOTIFY playbackChanged)

    Q_PROPERTY(DownloadManager* downloads READ downloads CONSTANT)
    Q_PROPERTY(LocalFailoverProxy* proxy READ proxy CONSTANT)
    Q_PROPERTY(VlcLauncher* vlc READ vlc CONSTANT)
    Q_PROPERTY(DesktopUpdater* updater READ updater CONSTANT)
    Q_PROPERTY(MusicController* music READ music CONSTANT)
    Q_PROPERTY(PersonalChannelController* personal READ personal CONSTANT)
    Q_PROPERTY(DriveController* drive READ drive CONSTANT)
    Q_PROPERTY(RealtimeSyncClient* sync READ sync CONSTANT)

public:
    explicit AppController(AppConfigStore* config,
                           AuroraApiClient* api,
                           LocalFailoverProxy* proxy,
                           DownloadManager* downloads,
                           VlcLauncher* vlc,
                           DesktopUpdater* updater,
                           QObject* parent = nullptr);

    bool authenticated() const;
    bool profileSelected() const;
    QString serverUrl() const;
    QString username() const;
    QString displayName() const;
    QString brandName() const;
    QString themeMode() const;
    bool isDark() const;
    QString downloadDir() const;
    QString playerEngine() const;
    QString multiServerMode() const;
    Q_INVOKABLE void setMultiServerMode(const QString& mode);
    double volume() const;
    void setVolume(double v);
    QString prefAudioLang() const;
    void setPrefAudioLang(const QString& lang);
    QString prefSubtitleLang() const;
    void setPrefSubtitleLang(const QString& lang);

    bool signupEnabled() const { return m_signupEnabled; }
    bool liveTvEnabled() const { return m_liveTvEnabled; }
    bool musicEnabled() const { return m_musicEnabled; }
    int clusterWorkers() const { return m_clusterWorkers; }
    QStringList clusterNodes() const { return m_clusterNodes; }

    bool authBusy() const { return m_authBusy; }
    QString authError() const { return m_authError; }
    bool homeLoading() const { return m_homeLoading; }
    bool catalogLoading() const { return m_catalogLoading; }
    bool quickSearchLoading() const { return m_quickSearchLoading; }
    bool detailLoading() const { return m_detailLoading; }
    bool liveLoading() const { return m_liveLoading; }
    bool syncingCatalog() const { return m_syncingCatalog; }
    QString toastMessage() const { return m_toastMessage; }

    QVariantMap featured() const { return m_featured; }
    QVariantList continueWatching() const { return m_continueWatching; }
    QVariantList myList() const { return m_myList; }
    QVariantList recentlyAdded() const { return m_recentlyAdded; }
    QVariantList movies() const { return m_movies; }
    QVariantList series() const { return m_series; }
    QStringList genres() const { return m_genres; }

    QVariantList catalogItems() const { return m_catalogItems; }
    int catalogTotal() const { return m_catalogTotal; }
    QVariantList quickSearchItems() const { return m_quickSearchItems; }
    int quickSearchTotal() const { return m_quickSearchTotal; }
    QVariantMap currentDetail() const { return m_currentDetail; }

    QVariantList profiles() const { return m_profiles; }
    QVariantMap activeProfile() const { return m_activeProfile; }
    bool canChangePassword() const { return m_canChangePassword; }

    QVariantList liveCategories() const { return m_liveCategories; }
    QVariantList liveCountries() const { return m_liveCountries; }
    QVariantList liveChannels() const { return m_liveChannels; }
    int liveTotal() const { return m_liveTotal; }
    bool liveHasMore() const { return m_liveHasMore; }
    QVariantMap liveEpgData() const { return m_liveEpgData; }

    QVariantMap currentPlayback() const { return m_currentPlayback; }

    DownloadManager* downloads() const { return m_downloads; }
    LocalFailoverProxy* proxy() const { return m_proxy; }
    VlcLauncher* vlc() const { return m_vlc; }
    DesktopUpdater* updater() const { return m_updater; }
    MusicController* music() const { return m_music; }
    PersonalChannelController* personal() const { return m_personal; }
    DriveController* drive() const { return m_drive; }
    RealtimeSyncClient* sync() const { return m_sync; }

    Q_INVOKABLE void bootstrap();
    Q_INVOKABLE void login(const QString& username, const QString& password);
    Q_INVOKABLE void registerAccount(const QString& username, const QString& password, const QString& displayName);
    Q_INVOKABLE void clearAuthError();
    Q_INVOKABLE void logout();
    Q_INVOKABLE void syncCatalogFromServer();

    Q_INVOKABLE void toggleTheme();
    Q_INVOKABLE void setThemeMode(const QString& mode);
    Q_INVOKABLE void setDownloadDir(const QString& dir);
    Q_INVOKABLE void setPlayerEngine(const QString& engine);
    Q_INVOKABLE void switchProfileRequest();
    Q_INVOKABLE void cancelProfileSwitch();

    Q_INVOKABLE void loadProfiles();
    Q_INVOKABLE void selectProfile(int profileId, bool hasPin, const QString& pin = QString());
    Q_INVOKABLE void createProfile(const QString& name, const QString& avatarId, const QString& pin, bool isKids);
    Q_INVOKABLE void updateProfile(int profileId, const QString& name, const QString& avatarId, const QString& pin, bool clearPin, bool isKids);
    Q_INVOKABLE void deleteProfile(int profileId);
    Q_INVOKABLE void changePassword(const QString& currentPassword, const QString& newPassword);

    Q_INVOKABLE void refreshHome();
    Q_INVOKABLE void searchCatalog(const QString& query, const QString& mediaType = QString(), const QString& genre = QString(), int limit = 60, int offset = 0, bool append = false);
    Q_INVOKABLE void quickSearch(const QString& query, int limit = 24);
    Q_INVOKABLE void clearQuickSearch();
    Q_INVOKABLE void openTitleDetail(qint64 titleId);
    Q_INVOKABLE bool playTitleQuick(const QVariantMap& titleObj);
    Q_INVOKABLE void toggleWatchlist(qint64 titleId, bool currentlyInList);
    Q_INVOKABLE void removeContinueWatching(qint64 titleId);

    Q_INVOKABLE void playMedia(qint64 titleId, int msgId, const QString& title, const QString& subtitleText,
                               const QString& streamUrl, const QString& downloadUrl, const QString& fileName,
                               const QString& qualityLabel, const QString& posterUrl, double resumeSec,
                               const QVariantList& subtitleTracks = QVariantList(), const QVariantMap& nextEpisode = QVariantMap(),
                               bool initialPaused = false, double initialSpeed = 1.0, qint64 sourceChannelId = 0);
    Q_INVOKABLE void playEpisodeItem(const QVariantMap& episodeObj);
    Q_INVOKABLE void prebufferNextEpisode();
    Q_INVOKABLE void playOfflineFile(const QString& downloadId);
    Q_INVOKABLE void openCurrentInVlc();
    Q_INVOKABLE void openUrlInVlc(const QString& url, const QString& title);
    Q_INVOKABLE void playStreamInVlc(qint64 titleId, int msgId, const QString& streamUrl, const QString& title, const QString& fileName = QString());
    Q_INVOKABLE void switchMirrorAndReload(double currentPositionSec);
    Q_INVOKABLE void reportProgress(qint64 positionMs, qint64 durationMs);
    Q_INVOKABLE void enqueueDownload(qint64 titleId, int msgId, const QString& title, const QString& fileName,
                                     const QString& qualityLabel, const QString& posterUrl, const QString& downloadUrl);

    Q_INVOKABLE void loadLiveFilters();
    Q_INVOKABLE void loadLiveChannels(const QString& category, const QString& country, const QString& query, bool favoritesOnly, int offset = 0, bool append = false);
    Q_INVOKABLE void loadLiveEpg(const QString& channelId);
    Q_INVOKABLE void toggleLiveFavorite(const QString& channelId, bool currentlyFav);
    Q_INVOKABLE void playLiveChannel(const QVariantMap& channel, int streamIndex = 0);

    Q_INVOKABLE void sendVideoHandoff(qint64 positionMs);
    Q_INVOKABLE void sendMusicHandoff();
    Q_INVOKABLE void acceptPendingHandoff();
    Q_INVOKABLE void launchPartyMedia(const QVariantMap& room);

    Q_INVOKABLE QString thumbSource(const QString& url) const;
    Q_INVOKABLE QString formatBytes(double bytes) const;
    Q_INVOKABLE QString formatDuration(double seconds) const;
    Q_INVOKABLE void showToast(const QString& message);
    Q_INVOKABLE void applyServerInfo(const QVariantMap& info);
    Q_INVOKABLE void openExternalUrl(const QString& url) const;
    Q_INVOKABLE QString urlToLocalPath(const QUrl& url) const;

signals:
    void sessionChanged();
    void settingsChanged();
    void serverInfoChanged();
    void busyChanged();
    void authErrorChanged();
    void toastChanged();
    void homeDataChanged();
    void catalogDataChanged();
    void quickSearchDataChanged();
    void detailDataChanged();
    void profilesDataChanged();
    void liveFiltersDataChanged();
    void liveChannelsDataChanged();
    void liveEpgDataChanged();
    void playbackChanged();

    void theaterRequested(const QVariantMap& playback);
    void theaterRemoteSyncRequested(qint64 positionMs, bool playing, double speed);
    void detailNavigationRequested(qint64 titleId);
    void pauseVideoForMusic();
    void pinChallengeRequired(int profileId, const QString& profileName, const QString& err);
    void passwordChangeResult(bool ok, const QString& err);

private:
    void clearProfileScopedData();
    void syncActiveProfileObject();
    void buildEpisodeContext(qint64 titleId, int currentMsgId, QVariantList* episodesOut, QVariantMap* nextEpOut) const;
    static void buildEpisodeContextFromDetail(const QVariantMap& detail, int currentMsgId,
                                              QVariantList* episodesOut, QVariantMap* nextEpOut,
                                              QVariantMap* currentEpOut = nullptr);
    void launchPendingPartyFromDetail(qint64 titleId, const QVariantMap& detail, const QVariantMap& room);
    void launchPartyMediaDirect(const QVariantMap& room);
    void finalizePlayMedia(qint64 titleId, int msgId, const QString& title, const QString& subtitleText,
                           const QString& streamUrl, const QString& downloadUrl, const QString& fileName,
                           const QString& qualityLabel, const QString& posterUrl, double resumeSec,
                           const QVariantList& subtitleTracks, const QVariantMap& nextEpisode,
                           bool initialPaused, double initialSpeed, bool isOffline, const QString& effectiveUrl);

    AppConfigStore* m_config = nullptr;
    AuroraApiClient* m_api = nullptr;
    LocalFailoverProxy* m_proxy = nullptr;
    DownloadManager* m_downloads = nullptr;
    VlcLauncher* m_vlc = nullptr;
    DesktopUpdater* m_updater = nullptr;
    MusicController* m_music = nullptr;
    PersonalChannelController* m_personal = nullptr;
    DriveController* m_drive = nullptr;
    RealtimeSyncClient* m_sync = nullptr;
    quint64 m_playLaunchSeq = 0;

    bool m_profilePicked = false;
    bool m_allowAutoSelectProfile = true;
    bool m_signupEnabled = true;
    bool m_liveTvEnabled = true;
    bool m_musicEnabled = true;
    int m_clusterWorkers = 0;
    QStringList m_clusterNodes;

    bool m_authBusy = false;
    QString m_authError;
    bool m_homeLoading = false;
    bool m_catalogLoading = false;
    bool m_quickSearchLoading = false;
    bool m_detailLoading = false;
    bool m_liveLoading = false;
    bool m_syncingCatalog = false;
    QString m_toastMessage;

    QVariantMap m_featured;
    QVariantList m_continueWatching;
    QVariantList m_myList;
    QVariantList m_recentlyAdded;
    QVariantList m_movies;
    QVariantList m_series;
    QStringList m_genres;

    QVariantList m_catalogItems;
    int m_catalogTotal = 0;
    bool m_catalogAppend = false;

    QVariantList m_quickSearchItems;
    int m_quickSearchTotal = 0;
    qint64 m_pendingDetailId = 0;
    qint64 m_pendingEpisodeHydrationTitleId = 0;

    QVariantMap m_currentDetail;

    QVariantList m_profiles;
    QVariantMap m_activeProfile;
    bool m_canChangePassword = false;
    int m_pendingPinProfileId = 0;
    QString m_pendingPinProfileName;

    QVariantList m_liveCategories;
    QVariantList m_liveCountries;
    QVariantList m_liveChannels;
    int m_liveTotal = 0;
    bool m_liveHasMore = false;
    bool m_liveAppend = false;
    QVariantMap m_liveEpgData;

    QString m_prebufferedNextEpKey;
    QVariantMap m_currentPlayback;
    QVariantMap m_pendingPartyLaunch;
    qint64 m_pendingPartyLaunchAtMs = 0;
};
