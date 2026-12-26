#pragma once

#include "core/PlaylistImportParser.hpp"
#include "core/SpotifyClient.hpp"

#include <QAbstractListModel>
#include <QHash>
#include <QList>
#include <QObject>
#include <QPointer>
#include <QSet>
#include <QStringList>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>
#include <functional>

class AppConfigStore;
class AuroraApiClient;
class MusicMp3Exporter;

class BulkMusicStudioController : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int totalCount READ totalCount NOTIFY summaryChanged)
    Q_PROPERTY(int matchedCount READ matchedCount NOTIFY summaryChanged)
    Q_PROPERTY(int reviewCount READ reviewCount NOTIFY summaryChanged)
    Q_PROPERTY(int duplicateCount READ duplicateCount NOTIFY summaryChanged)
    Q_PROPERTY(int notFoundCount READ notFoundCount NOTIFY summaryChanged)
    Q_PROPERTY(int checkedCount READ checkedCount NOTIFY summaryChanged)
    Q_PROPERTY(bool searching READ searching NOTIFY summaryChanged)
    Q_PROPERTY(int pendingSearchCount READ pendingSearchCount NOTIFY summaryChanged)

    Q_PROPERTY(bool savingPlaylist READ savingPlaylist NOTIFY summaryChanged)
    Q_PROPERTY(QString saveProgressText READ saveProgressText NOTIFY summaryChanged)
    Q_PROPERTY(bool autoDownloadHighConfidence READ autoDownloadHighConfidence WRITE setAutoDownloadHighConfidence NOTIFY settingsChanged)
    Q_PROPERTY(QString playlistName READ playlistName WRITE setPlaylistName NOTIFY settingsChanged)
    Q_PROPERTY(QString statusMessage READ statusMessage NOTIFY statusChanged)
    Q_PROPERTY(bool statusIsError READ statusIsError NOTIFY statusChanged)

    Q_PROPERTY(bool spotifyConnected READ spotifyConnected NOTIFY spotifyChanged)
    Q_PROPERTY(bool spotifyHasUserAuth READ spotifyHasUserAuth NOTIFY spotifyChanged)
    Q_PROPERTY(QString spotifyAuthMode READ spotifyAuthMode NOTIFY spotifyChanged)
    Q_PROPERTY(QString spotifyClientId READ spotifyClientId NOTIFY spotifyChanged)
    Q_PROPERTY(QString spotifyRedirectUri READ spotifyRedirectUri NOTIFY spotifyChanged)
    Q_PROPERTY(bool spotifyCredentialsNeeded READ spotifyCredentialsNeeded NOTIFY spotifyChanged)
    Q_PROPERTY(QString spotifyCredentialsReason READ spotifyCredentialsReason NOTIFY spotifyChanged)
    Q_PROPERTY(bool spotifyLoading READ spotifyLoading NOTIFY spotifyChanged)
    Q_PROPERTY(QVariantList spotifyUserPlaylists READ spotifyUserPlaylists NOTIFY spotifyChanged)
    Q_PROPERTY(QStringList previewCovers READ previewCovers NOTIFY summaryChanged)
    Q_PROPERTY(int totalDurationSec READ totalDurationSec NOTIFY summaryChanged)
    Q_PROPERTY(double estimatedCheckedBytes READ estimatedCheckedBytes NOTIFY summaryChanged)

public:
    enum Roles {
        RowIdRole = Qt::UserRole + 1,
        RawQueryRole,
        ReqTitleRole,
        ReqArtistRole,
        ReqAlbumRole,
        ReqDurationRole,
        CheckedRole,
        MatchStateRole,
        MatchScoreRole,
        DuplicateReasonRole,
        DuplicateOverrideRole,
        MatchedSongRole,
        CandidatesRole,
        ExportJobIdRole,
        ExportStageRole,
        ExportProgressRole,
        ExportErrorRole,
        OutputPathRole
    };

    using SongNormalizer = std::function<QVariantMap(const QVariantMap&)>;
    using PlayAllCallback = std::function<void(const QVariantList& songs, const QString& label)>;
    using LibraryRefreshCallback = std::function<void()>;

    explicit BulkMusicStudioController(AppConfigStore* config,
                                       AuroraApiClient* api,
                                       MusicMp3Exporter* exporter,
                                       QObject* parent = nullptr);
    ~BulkMusicStudioController() override;

    int rowCount(const QModelIndex& parent = QModelIndex()) const override;
    QVariant data(const QModelIndex& index, int role = Qt::DisplayRole) const override;
    QHash<int, QByteArray> roleNames() const override;

    int totalCount() const { return m_rows.size(); }
    int matchedCount() const;
    int reviewCount() const;
    int duplicateCount() const;
    int notFoundCount() const;
    int checkedCount() const;
    bool searching() const;
    int pendingSearchCount() const;

    bool savingPlaylist() const { return m_savingPlaylist; }
    QString saveProgressText() const { return m_saveProgressText; }
    bool autoDownloadHighConfidence() const;
    Q_INVOKABLE void setAutoDownloadHighConfidence(bool enabled);
    QString playlistName() const { return m_playlistName; }
    Q_INVOKABLE void setPlaylistName(const QString& name);
    QString statusMessage() const { return m_statusMessage; }
    bool statusIsError() const { return m_statusIsError; }

    bool spotifyConnected() const;
    bool spotifyHasUserAuth() const;
    QString spotifyAuthMode() const;
    QString spotifyClientId() const;
    QString spotifyRedirectUri() const;
    bool spotifyCredentialsNeeded() const { return m_spotifyCredsNeeded; }
    QString spotifyCredentialsReason() const { return m_spotifyCredsReason; }
    bool spotifyLoading() const { return m_spotifyLoading; }
    QVariantList spotifyUserPlaylists() const { return m_spotifyUserPlaylists; }
    QStringList previewCovers() const;
    int totalDurationSec() const;
    double estimatedCheckedBytes() const;

    void setSongNormalizer(SongNormalizer fn) { m_normalizer = std::move(fn); }
    void setPlayAllCallback(PlayAllCallback fn) { m_playAllCb = std::move(fn); }
    void setLibraryRefreshCallback(LibraryRefreshCallback fn) { m_refreshLibCb = std::move(fn); }
    SpotifyClient* spotifyClient() const { return m_spotify; }

    Q_INVOKABLE int importBulkText(const QString& rawText, const QString& nameOverride = QString());
    Q_INVOKABLE int importLocalFile(const QString& localPathOrUrl);
    Q_INVOKABLE void importSpotifyUrl(const QString& urlOrUri);

    Q_INVOKABLE void connectSpotify(const QString& clientId);
    Q_INVOKABLE void saveSpotifyClientCredentials(const QString& clientId, const QString& clientSecret);
    Q_INVOKABLE void dismissSpotifyCredentialsPrompt();
    Q_INVOKABLE void disconnectSpotify();
    Q_INVOKABLE void loadSpotifyPlaylists();
    Q_INVOKABLE void importSpotifyPlaylist(const QString& playlistId, const QString& name = QString());
    Q_INVOKABLE void importSpotifyLikedSongs();
    Q_INVOKABLE void copyTextToClipboard(const QString& text);

    Q_INVOKABLE void setRowChecked(const QString& rowId, bool checked);
    Q_INVOKABLE void setAllChecked(bool checked, const QString& filterState = QStringLiteral("all"));
    Q_INVOKABLE void setPartChecked(int startIdx, int endIdx, bool checked);
    Q_INVOKABLE void keepDuplicate(const QString& rowId);
    Q_INVOKABLE void swapCandidate(const QString& rowId, int candidateIndex);
    Q_INVOKABLE void rematchRow(const QString& rowId, const QString& customQuery);
    Q_INVOKABLE void removeRow(const QString& rowId);
    Q_INVOKABLE void retryUnmatched();
    Q_INVOKABLE void recomputeDuplicates();
    Q_INVOKABLE void clearCompletedRows();
    Q_INVOKABLE void clearAll();

    Q_INVOKABLE int downloadCheckedAsMp3(const QVariantMap& overrides = QVariantMap());
    Q_INVOKABLE int downloadPartAsMp3(int startIdx, int endIdx, const QVariantMap& overrides = QVariantMap());
    Q_INVOKABLE void saveCheckedAsAuroraPlaylist(const QString& name, const QString& description = QString());
    Q_INVOKABLE void playCheckedAll();

signals:
    void summaryChanged();
    void settingsChanged();
    void statusChanged();
    void spotifyChanged();
    void toastRequested(const QString& message);
    void playlistSaved(const QString& name, int addedCount);

private:
    struct StudioRow {
        QString rowId;
        ImportedTrackRequest req;
        bool checked = false;
        QString matchState = QStringLiteral("Pending"); // Pending|Searching|Matched|Review|NotFound|Duplicate
        int matchScore = 0;
        QString duplicateReason;
        bool duplicateOverride = false;
        QVariantMap matchedSong;
        QVariantList candidates;
        int searchRetries = 0;
        QString customQuery;

        QString exportJobId;
        QString exportStage;
        double exportProgress = 0.0;
        QString exportError;
        QString outputPath;
    };

    QString statePath() const;
    void loadState();
    void scheduleSaveState();
    void flushSaveState();
    void setStatus(const QString& msg, bool isError = false);
    int indexOfRow(const QString& rowId) const;
    void emitRowChanged(int row);
    int appendRequests(const QList<ImportedTrackRequest>& reqs, const QString& suggestedName);
    void pumpSearchQueue();
    void runSearchForRow(int idx);
    void applyCandidatesToRow(int idx, const QVariantList& songs);
    void enqueueSingleAutoDownload(int idx);
    void pushNextPlaylistSong(qint64 playlistId, const QString& name, QVariantList remaining,
                              int total, int added, int failed, QString firstError);
    QVariantList checkedMatchedSongs() const;

    AppConfigStore* m_config = nullptr;
    QPointer<AuroraApiClient> m_api;
    QPointer<MusicMp3Exporter> m_exporter;
    SpotifyClient* m_spotify = nullptr;

    SongNormalizer m_normalizer;
    PlayAllCallback m_playAllCb;
    LibraryRefreshCallback m_refreshLibCb;

    QList<StudioRow> m_rows;
    QHash<QString, QString> m_jobToRowId;
    QHash<QString, QVariantList> m_queryCache;
    quint64 m_nextRowSeq = 1;
    int m_activeSearches = 0;

    QString m_playlistName;
    QString m_statusMessage;
    bool m_statusIsError = false;
    bool m_savingPlaylist = false;
    QString m_saveProgressText;

    bool m_spotifyCredsNeeded = false;
    QString m_spotifyCredsReason;
    bool m_spotifyLoading = false;
    QVariantList m_spotifyUserPlaylists;

    QTimer m_saveTimer;
    QTimer m_autoClearTimer;
    bool m_dirty = false;
};
