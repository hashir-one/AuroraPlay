#pragma once

#include <QJsonValue>
#include <QList>
#include <QObject>
#include <QSet>
#include <QStringList>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>

class AppConfigStore;
class AuroraApiClient;
class MpvAudioPlayer;

class MusicController : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool hasTrack READ hasTrack NOTIFY playbackStateChanged)
    Q_PROPERTY(bool playing READ playing NOTIFY playbackStateChanged)
    Q_PROPERTY(bool paused READ paused NOTIFY playbackStateChanged)
    Q_PROPERTY(bool buffering READ buffering NOTIFY playbackStateChanged)
    Q_PROPERTY(double position READ position NOTIFY progressChanged)
    Q_PROPERTY(double duration READ duration NOTIFY progressChanged)
    Q_PROPERTY(double progressRatio READ progressRatio NOTIFY progressChanged)
    Q_PROPERTY(double volume READ volume WRITE setVolume NOTIFY settingsChanged)
    Q_PROPERTY(double speed READ speed WRITE setSpeed NOTIFY settingsChanged)
    Q_PROPERTY(QString bitrate READ bitrate WRITE setBitrate NOTIFY settingsChanged)
    Q_PROPERTY(bool preferProxy READ preferProxy WRITE setPreferProxy NOTIFY settingsChanged)
    Q_PROPERTY(bool shuffle READ shuffle WRITE setShuffle NOTIFY queueChanged)
    Q_PROPERTY(QString repeatMode READ repeatMode WRITE setRepeatMode NOTIFY queueChanged)
    Q_PROPERTY(QVariantMap currentTrack READ currentTrack NOTIFY playbackStateChanged)
    Q_PROPERTY(QString currentSongId READ currentSongId NOTIFY playbackStateChanged)
    Q_PROPERTY(bool isCurrentLiked READ isCurrentLiked NOTIFY playbackStateChanged)
    Q_PROPERTY(bool hasSavedResume READ hasSavedResume NOTIFY playbackStateChanged)

    Q_PROPERTY(bool expandedStage READ expandedStage WRITE setExpandedStage NOTIFY uiStateChanged)
    Q_PROPERTY(bool miniDismissed READ miniDismissed WRITE setMiniDismissed NOTIFY uiStateChanged)

    Q_PROPERTY(QString sleepTimerMode READ sleepTimerMode NOTIFY settingsChanged)
    Q_PROPERTY(int sleepRemainingSec READ sleepRemainingSec NOTIFY settingsChanged)

    Q_PROPERTY(bool eqEnabled READ eqEnabled WRITE setEqEnabled NOTIFY eqChanged)
    Q_PROPERTY(QString eqPreset READ eqPreset NOTIFY eqChanged)
    Q_PROPERTY(QVariantList eqBands READ eqBands NOTIFY eqChanged)
    Q_PROPERTY(QStringList eqPresetNames READ eqPresetNames CONSTANT)

    Q_PROPERTY(QVariantList queue READ queue NOTIFY queueChanged)
    Q_PROPERTY(int queueIndex READ queueIndex NOTIFY queueChanged)

    Q_PROPERTY(bool lyricsLoading READ lyricsLoading NOTIFY lyricsChanged)
    Q_PROPERTY(bool lyricsSynced READ lyricsSynced NOTIFY lyricsChanged)
    Q_PROPERTY(QVariantList lyricsLines READ lyricsLines NOTIFY lyricsChanged)
    Q_PROPERTY(QString lyricsPlain READ lyricsPlain NOTIFY lyricsChanged)
    Q_PROPERTY(QString lyricsSource READ lyricsSource NOTIFY lyricsChanged)
    Q_PROPERTY(int activeLyricIndex READ activeLyricIndex NOTIFY progressChanged)

    Q_PROPERTY(bool homeLoading READ homeLoading NOTIFY homeChanged)
    Q_PROPERTY(QVariantMap homeData READ homeData NOTIFY homeChanged)
    Q_PROPERTY(QVariantList likes READ likes NOTIFY libraryChanged)
    Q_PROPERTY(QVariantList history READ history NOTIFY libraryChanged)
    Q_PROPERTY(QVariantList playlists READ playlists NOTIFY libraryChanged)
    Q_PROPERTY(QVariantList following READ following NOTIFY libraryChanged)
    Q_PROPERTY(QVariantList blocked READ blocked NOTIFY libraryChanged)
    Q_PROPERTY(QVariantList searchHistory READ searchHistory NOTIFY libraryChanged)
    Q_PROPERTY(QVariantMap analytics READ analytics NOTIFY analyticsChanged)

    Q_PROPERTY(QString searchQuery READ searchQuery NOTIFY searchChanged)
    Q_PROPERTY(bool searchLoading READ searchLoading NOTIFY searchChanged)
    Q_PROPERTY(QVariantMap searchResults READ searchResults NOTIFY searchChanged)

    Q_PROPERTY(bool detailLoading READ detailLoading NOTIFY detailChanged)
    Q_PROPERTY(QString detailType READ detailType NOTIFY detailChanged)
    Q_PROPERTY(QVariantMap detailData READ detailData NOTIFY detailChanged)

    Q_PROPERTY(int offlineCount READ offlineCount NOTIFY offlineChanged)
    Q_PROPERTY(QVariantList offlineTracks READ offlineTracks NOTIFY offlineChanged)
    Q_PROPERTY(QStringList activeDownloadIds READ activeDownloadIds NOTIFY offlineChanged)

public:
    explicit MusicController(AppConfigStore* config, AuroraApiClient* api, QObject* parent = nullptr);
    ~MusicController() override;

    bool hasTrack() const { return !m_currentTrack.isEmpty(); }
    bool playing() const { return hasTrack() && !paused(); }
    bool paused() const;
    bool buffering() const;
    double position() const;
    double duration() const;
    double progressRatio() const;
    double volume() const { return m_volume; }
    double speed() const { return m_speed; }
    QString bitrate() const { return m_bitrate; }
    bool preferProxy() const { return m_preferProxy; }
    bool shuffle() const { return m_shuffle; }
    QString repeatMode() const { return m_repeatMode; }
    QVariantMap currentTrack() const { return m_currentTrack; }
    QString currentSongId() const { return m_currentTrack.value(QStringLiteral("id")).toString(); }
    bool isCurrentLiked() const;
    bool hasSavedResume() const { return m_hasSavedResume; }

    bool expandedStage() const { return m_expandedStage; }
    void setExpandedStage(bool expanded);
    bool miniDismissed() const { return m_miniDismissed; }
    void setMiniDismissed(bool dismissed);

    QString sleepTimerMode() const { return m_sleepTimerMode; }
    int sleepRemainingSec() const { return m_sleepRemainingSec; }

    bool eqEnabled() const { return m_eqEnabled; }
    QString eqPreset() const { return m_eqPreset; }
    QVariantList eqBands() const;
    QStringList eqPresetNames() const;

    QVariantList queue() const { return m_queue; }
    int queueIndex() const { return m_queueIndex; }

    bool lyricsLoading() const { return m_lyricsLoading; }
    bool lyricsSynced() const { return m_lyricsSynced; }
    QVariantList lyricsLines() const { return m_lyricsLines; }
    QString lyricsPlain() const { return m_lyricsPlain; }
    QString lyricsSource() const { return m_lyricsSource; }
    int activeLyricIndex() const;

    bool homeLoading() const { return m_homeLoading; }
    QVariantMap homeData() const { return m_homeData; }
    QVariantList likes() const { return m_likes; }
    QVariantList history() const { return m_history; }
    QVariantList playlists() const { return m_playlists; }
    QVariantList following() const { return m_following; }
    QVariantList blocked() const { return m_blocked; }
    QVariantList searchHistory() const { return m_searchHistory; }
    QVariantMap analytics() const { return m_analytics; }

    QString searchQuery() const { return m_searchQuery; }
    bool searchLoading() const { return m_searchLoading; }
    QVariantMap searchResults() const { return m_searchResults; }

    bool detailLoading() const { return m_detailLoading; }
    QString detailType() const { return m_detailType; }
    QVariantMap detailData() const { return m_detailData; }

    int offlineCount() const { return m_offlineIndex.size(); }
    QVariantList offlineTracks() const;
    QStringList activeDownloadIds() const { return m_activeDownloadIds.values(); }

    void handleSessionState(bool authenticated, const QString& username, int profileId);
    void pauseForExternalVideo();

    // Pure helpers (unit-tested cleanly in auroraplay_tests)
    static QVariantList parseSyncedLyrics(const QString& lrcText);
    static int findActiveLyricIndex(const QVariantList& lines, qint64 positionMs);
    static QVariantMap normalizeSong(const QVariantMap& raw, const AuroraApiClient* api = nullptr);
    static QList<double> presetGains(const QString& presetName);

    Q_INVOKABLE void loadHome(bool force = false);
    Q_INVOKABLE void loadLibrary();
    Q_INVOKABLE void loadAnalytics(int days = 30);

    Q_INVOKABLE void search(const QString& query, bool saveToHistory = true);
    Q_INVOKABLE void clearSearch();
    Q_INVOKABLE void deleteSearchHistoryQuery(const QString& query = QString());

    Q_INVOKABLE void openAlbum(const QString& albumId);
    Q_INVOKABLE void openArtist(const QString& artistId);
    Q_INVOKABLE void openCatalogPlaylist(const QString& playlistId);
    Q_INVOKABLE void openUserPlaylist(qint64 playlistId);
    Q_INVOKABLE void openMixDetail(const QVariantMap& mixObj);
    Q_INVOKABLE void clearDetail();

    Q_INVOKABLE void playSong(const QVariantMap& song, const QVariantList& contextQueue = QVariantList(), int startIndex = -1, double startSec = 0.0);
    Q_INVOKABLE void playQueueIndex(int index);
    Q_INVOKABLE void togglePlayPause();
    Q_INVOKABLE void stopAndDismiss();
    Q_INVOKABLE void seekAbsolute(double sec);
    Q_INVOKABLE void seekRelative(double deltaSec);
    Q_INVOKABLE void nextTrack(bool autoAdvance = false);
    Q_INVOKABLE void previousTrack();

    Q_INVOKABLE void addToQueue(const QVariantMap& song, bool playNext = false);
    Q_INVOKABLE void removeFromQueue(int index);
    Q_INVOKABLE void moveQueueItem(int fromIndex, int toIndex);
    Q_INVOKABLE void clearQueue();
    Q_INVOKABLE void saveQueueAsPlaylist(const QString& name);
    Q_INVOKABLE void startRadioFromSong(const QVariantMap& song);

    Q_INVOKABLE void toggleLike(const QVariantMap& song);
    Q_INVOKABLE void toggleFollowArtist(const QString& artistId, const QString& artistName, const QString& imageUrl);
    Q_INVOKABLE void blockEntity(const QString& entityType, const QString& entityId, const QString& label);
    Q_INVOKABLE void unblockEntity(const QString& entityType, const QString& entityId);

    Q_INVOKABLE void createPlaylist(const QString& name, const QString& description = QString());
    Q_INVOKABLE void renamePlaylist(qint64 playlistId, const QString& name, const QString& description = QString());
    Q_INVOKABLE void deletePlaylist(qint64 playlistId);
    Q_INVOKABLE void addSongToPlaylist(qint64 playlistId, const QVariantMap& song);
    Q_INVOKABLE void removeSongFromPlaylist(qint64 playlistId, const QString& songId);

    Q_INVOKABLE void setVolume(double vol);
    Q_INVOKABLE void setSpeed(double rate);
    Q_INVOKABLE void setBitrate(const QString& bitrate);
    Q_INVOKABLE void setPreferProxy(bool prefer);
    Q_INVOKABLE void setShuffle(bool enabled);
    Q_INVOKABLE void cycleRepeatMode();
    Q_INVOKABLE void setRepeatMode(const QString& mode);

    Q_INVOKABLE void setEqEnabled(bool enabled);
    Q_INVOKABLE void applyEqPreset(const QString& presetName);
    Q_INVOKABLE void setEqBandGain(int index, double gainDb);
    Q_INVOKABLE void setSleepTimer(const QString& mode);

    Q_INVOKABLE bool isSongDownloaded(const QString& songId) const;
    Q_INVOKABLE bool isSongDownloading(const QString& songId) const;
    Q_INVOKABLE void downloadSongOffline(const QVariantMap& song);
    Q_INVOKABLE void removeOfflineSong(const QString& songId);
    Q_INVOKABLE void fetchLyricsForCurrent(bool force = false);

    Q_INVOKABLE QString formatDuration(double seconds) const;

signals:
    void playbackStateChanged();
    void progressChanged();
    void settingsChanged();
    void uiStateChanged();
    void eqChanged();
    void queueChanged();
    void lyricsChanged();
    void homeChanged();
    void libraryChanged();
    void analyticsChanged();
    void searchChanged();
    void detailChanged();
    void offlineChanged();
    void toastRequested(const QString& message);
    void musicPlaybackStarted();

private:
    QString prefsPath() const;
    QString resumeStatePath() const;
    QString offlineMusicDir() const;
    QString offlineIndexPath() const;

    void loadPrefs();
    void savePrefs();
    void loadLocalResumeState();
    void scheduleResumeSave(bool syncServerNow = false);
    void flushResumeSave(bool syncServer);
    void loadOfflineIndex();
    void saveOfflineIndex();

    void startTrackCandidateLoad(double startPosSec, bool emitStartEvent);
    QStringList buildCandidateUrls(const QVariantMap& song) const;
    void handlePlayerEnded(bool reachedEof, const QString& error);
    void recordServerEvent(const QString& eventType, const QVariantMap& song, int posSec);
    void applyRestoredSnapshot(const QVariantMap& songRaw, const QVariantList& queueRaw, int posSec, qint64 updatedEpochMs);
    void refreshLikedFlagsOnModels();
    static QVariantMap stripToServerSong(const QVariantMap& song);
    static QString bestImageUrl(const QVariant& imagesVar);

    AppConfigStore* m_config = nullptr;
    AuroraApiClient* m_api = nullptr;
    MpvAudioPlayer* m_player = nullptr;

    QString m_sessionUser;
    int m_sessionProfileId = 0;
    QString m_sessionId;

    bool m_homeLoading = false;
    bool m_homeLoaded = false;
    bool m_searchLoading = false;
    bool m_detailLoading = false;
    bool m_lyricsLoading = false;

    quint64 m_searchSeq = 0;
    quint64 m_detailSeq = 0;
    quint64 m_lyricsSeq = 0;

    QVariantMap m_currentTrack;
    QVariantList m_queue;
    int m_queueIndex = -1;
    QStringList m_candidates;
    int m_candidateIdx = 0;
    bool m_audioLoadedForCurrent = false;
    double m_restoredPosSec = 0.0;
    bool m_hasSavedResume = false;
    qint64 m_localUpdatedMs = 0;

    bool m_expandedStage = false;
    bool m_miniDismissed = false;

    double m_volume = 85.0;
    double m_speed = 1.0;
    QString m_bitrate = QStringLiteral("320kbps");
    bool m_preferProxy = false;
    bool m_shuffle = false;
    QString m_repeatMode = QStringLiteral("off");

    bool m_eqEnabled = false;
    QString m_eqPreset = QStringLiteral("Flat");
    QList<double> m_eqBands = QList<double>(10, 0.0);

    QString m_sleepTimerMode = QStringLiteral("off");
    int m_sleepRemainingSec = 0;
    QTimer m_sleepCountdown;

    QTimer m_resumeDebounce;
    QTimer m_serverSyncTimer;
    bool m_pendingServerSync = false;

    bool m_lyricsSynced = false;
    QVariantList m_lyricsLines;
    QString m_lyricsPlain;
    QString m_lyricsSource;
    QString m_lyricsSongId;

    QVariantMap m_homeData;
    QVariantList m_likes;
    QSet<QString> m_likedIds;
    QVariantList m_history;
    QVariantList m_playlists;
    QVariantList m_following;
    QVariantList m_blocked;
    QVariantList m_searchHistory;
    QVariantMap m_analytics;

    QString m_searchQuery;
    QVariantMap m_searchResults;
    QString m_detailType;
    QVariantMap m_detailData;

    QVariantMap m_offlineIndex; // songId -> track map + local_path
    QSet<QString> m_activeDownloadIds;
};
