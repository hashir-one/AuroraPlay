#pragma once

#include <QAbstractListModel>
#include <QHash>
#include <QList>
#include <QMutex>
#include <QObject>
#include <QPointer>
#include <QSet>
#include <QStringList>
#include <QThreadPool>
#include <QVariantList>
#include <QVariantMap>
#include <atomic>
#include <functional>
#include <memory>

class AppConfigStore;
class AuroraApiClient;
class QFile;
class QNetworkReply;
struct Id3Metadata;

class MusicMp3Exporter : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(bool active READ active NOTIFY summaryChanged)
    Q_PROPERTY(int totalCount READ totalCount NOTIFY summaryChanged)
    Q_PROPERTY(int completedCount READ completedCount NOTIFY summaryChanged)
    Q_PROPERTY(int failedCount READ failedCount NOTIFY summaryChanged)
    Q_PROPERTY(int activeCount READ activeCount NOTIFY summaryChanged)
    Q_PROPERTY(double overallProgress READ overallProgress NOTIFY summaryChanged)
    Q_PROPERTY(QString currentStageText READ currentStageText NOTIFY summaryChanged)

    Q_PROPERTY(QString exportDir READ exportDir WRITE setExportDir NOTIFY settingsChanged)
    Q_PROPERTY(QString defaultExportDir READ defaultExportDir CONSTANT)
    Q_PROPERTY(QStringList savedFolders READ savedFolders NOTIFY settingsChanged)
    Q_PROPERTY(int bitrate READ bitrate WRITE setBitrate NOTIFY settingsChanged)
    Q_PROPERTY(bool embedArt READ embedArt WRITE setEmbedArt NOTIFY settingsChanged)
    Q_PROPERTY(bool carStereoMode READ carStereoMode WRITE setCarStereoMode NOTIFY settingsChanged)
    Q_PROPERTY(QString folderLayout READ folderLayout WRITE setFolderLayout NOTIFY settingsChanged)
    Q_PROPERTY(bool prefixTrackNumber READ prefixTrackNumber WRITE setPrefixTrackNumber NOTIFY settingsChanged)
    Q_PROPERTY(bool writeM3uPlaylist READ writeM3uPlaylist WRITE setWriteM3uPlaylist NOTIFY settingsChanged)
    Q_PROPERTY(bool skipExisting READ skipExisting WRITE setSkipExisting NOTIFY settingsChanged)
    Q_PROPERTY(bool skipDuplicates READ skipDuplicates WRITE setSkipDuplicates NOTIFY settingsChanged)
    Q_PROPERTY(bool continueNumbering READ continueNumbering WRITE setContinueNumbering NOTIFY settingsChanged)
    Q_PROPERTY(int nextTrackNumberPreview READ nextTrackNumberPreview NOTIFY drivesChanged)

    Q_PROPERTY(QVariantList removableDrives READ removableDrives NOTIFY drivesChanged)
    Q_PROPERTY(double destinationFreeBytes READ destinationFreeBytes NOTIFY drivesChanged)
    Q_PROPERTY(bool destinationIsRemovable READ destinationIsRemovable NOTIFY drivesChanged)
    Q_PROPERTY(QString destinationFsType READ destinationFsType NOTIFY drivesChanged)
    Q_PROPERTY(QString destinationLabel READ destinationLabel NOTIFY drivesChanged)

public:
    enum Roles {
        JobIdRole = Qt::UserRole + 1,
        SongIdRole,
        TitleRole,
        ArtistRole,
        AlbumRole,
        CoverUrlRole,
        TrackNumberRole,
        StageRole,
        ProgressRole,
        OutputPathRole,
        DestDirRole,
        ErrorRole
    };

    explicit MusicMp3Exporter(AppConfigStore* config, AuroraApiClient* api, QObject* parent = nullptr);
    ~MusicMp3Exporter() override;

    int rowCount(const QModelIndex& parent = QModelIndex()) const override;
    QVariant data(const QModelIndex& index, int role = Qt::DisplayRole) const override;
    QHash<int, QByteArray> roleNames() const override;

    bool active() const;
    int totalCount() const { return m_jobs.size(); }
    int completedCount() const;
    int failedCount() const;
    int activeCount() const;
    double overallProgress() const;
    QString currentStageText() const;

    QString exportDir() const;
    QString defaultExportDir() const;
    Q_INVOKABLE void setExportDir(const QString& dir);

    QStringList savedFolders() const;
    int bitrate() const;
    Q_INVOKABLE void setBitrate(int kbps);
    bool embedArt() const;
    Q_INVOKABLE void setEmbedArt(bool enabled);
    bool carStereoMode() const;
    Q_INVOKABLE void setCarStereoMode(bool enabled);
    QString folderLayout() const;
    Q_INVOKABLE void setFolderLayout(const QString& layout);
    bool prefixTrackNumber() const;
    Q_INVOKABLE void setPrefixTrackNumber(bool enabled);
    bool writeM3uPlaylist() const;
    Q_INVOKABLE void setWriteM3uPlaylist(bool enabled);
    bool skipExisting() const;
    Q_INVOKABLE void setSkipExisting(bool enabled);
    bool skipDuplicates() const;
    Q_INVOKABLE void setSkipDuplicates(bool enabled);
    bool continueNumbering() const;
    Q_INVOKABLE void setContinueNumbering(bool enabled);
    int nextTrackNumberPreview() const;

    QVariantList removableDrives() const { return m_removableDrives; }
    double destinationFreeBytes() const { return static_cast<double>(m_destFreeBytes); }
    bool destinationIsRemovable() const { return m_destIsRemovable; }
    QString destinationFsType() const { return m_destFsType; }
    QString destinationLabel() const { return m_destLabel; }

    using CandidateResolver = std::function<QStringList(const QVariantMap&)>;
    void setCandidateResolver(CandidateResolver resolver);

    // Pure helpers (unit-tested cleanly in auroraplay_tests)
    static QString buildOutputFileName(const QVariantMap& song, int trackNumber1Based,
                                       bool carStereoMode, bool prefixTrackNumber,
                                       int maxTrackNumberHint = 99);
    static QString resolveCollisionFreePath(const QString& dir, const QString& fileName,
                                            QSet<QString>& reservedLowerPaths, bool skipExisting);
    static QByteArray buildM3uContent(const QStringList& relativeFiles, bool asciiOnly);
    static bool transcodeAndTagToMp3(const QString& inputMediaPath,
                                     const QString& outputMp3Path,
                                     int bitrateKbps,
                                     bool carStereoMode,
                                     const Id3Metadata& meta,
                                     std::atomic<bool>* cancelFlag,
                                     QString* errorOut = nullptr);

    Q_INVOKABLE void refreshDrives();
    Q_INVOKABLE void addSavedFolder(const QString& dir);
    Q_INVOKABLE void removeSavedFolder(const QString& dir);
    Q_INVOKABLE void applyPreset(const QString& presetName); // "standard" | "car_stereo"
    Q_INVOKABLE double estimateBatchBytes(const QVariantList& tracks, int bitrateKbps) const;
    Q_INVOKABLE QVariantMap analyzeBatchForFolder(const QVariantList& tracks,
                                                  const QString& collectionName = QString(),
                                                  const QString& destDir = QString(),
                                                  const QString& folderLayoutOverride = QString(),
                                                  bool continueNum = true) const;
    Q_INVOKABLE int enqueueBatch(const QVariantList& tracks, const QString& collectionName = QString(),
                                 const QVariantMap& overrides = QVariantMap());
    Q_INVOKABLE QVariantMap enqueueBatchDetailed(const QVariantList& tracks,
                                                 const QString& collectionName = QString(),
                                                 const QVariantMap& overrides = QVariantMap());
    Q_INVOKABLE void cancelItem(const QString& jobId);
    Q_INVOKABLE void cancelAll();
    Q_INVOKABLE void retryFailed();
    Q_INVOKABLE void clearCompleted();
    Q_INVOKABLE void openExportFolder() const;
    Q_INVOKABLE void revealFile(const QString& filePath) const;
    Q_INVOKABLE void openFile(const QString& filePath) const;

signals:
    void summaryChanged();
    void settingsChanged();
    void drivesChanged();
    void toastRequested(const QString& message);
    void jobUpdated(const QString& jobId, const QString& stage, double progress,
                    const QString& outputPath, const QString& error);
    void batchCompleted(int doneCount, int failedCount, int skippedCount, bool removableDrive);

private:
    struct ExportJob {
        QString jobId;
        QString batchId;
        QString songId;
        QVariantMap song;
        QString title;
        QString artist;
        QString album;
        QString year;
        QString coverUrl;
        int trackNumber = 0;

        QString destDir;
        QString outputPath;
        QString relativeName;
        int assignedNumber = 0;
        QString tempMediaPath;
        QString tempMp3Path;
        QStringList candidateUrls;
        int candidateIdx = 0;

        int bitrate = 320;
        bool embedArt = true;
        bool carStereoMode = false;
        bool skipExisting = true;
        bool skipDuplicates = true;
        bool destIsRemovable = false;
        bool reusingLocalInput = false;

        QByteArray coverBytes;
        QString stage = QStringLiteral("Queued"); // Queued|Downloading|Converting|Tagging|Copying|Done|Failed|Skipped|Cancelled
        double progress = 0.0;
        QString error;

        std::shared_ptr<std::atomic<bool>> cancelFlag = std::make_shared<std::atomic<bool>>(false);
        QPointer<QNetworkReply> activeReply;
        QPointer<QNetworkReply> coverReply;
        QFile* tempMediaFile = nullptr;
    };

    struct BatchTracker {
        QString collectionName;
        QString destDir;
        bool writeM3u = false;
        bool carStereoMode = false;
        bool destIsRemovable = false;
        int total = 0;
        int done = 0;
        int failed = 0;
        int skipped = 0;
        int cancelled = 0;
        QStringList jobIdsOrder;
    };

    QString tempWorkDir() const;
    int indexOfJob(const QString& jobId) const;
    void emitRowChanged(int row);
    void pumpQueue();
    void startDownloadForJob(int idx);
    void startCoverFetchIfNeeded(int idx);
    void finishDownloadAttempt(const QString& jobId, bool ok, const QString& errMsg);
    void startEncodeWorker(int idx);
    void markJobFinished(const QString& jobId, const QString& stage, const QString& errMsg);
    void finalizeBatchIfComplete(const QString& batchId);
    void cleanupJobTemps(ExportJob& job);
    void updateDestinationMeta();

    AppConfigStore* m_config = nullptr;
    QPointer<AuroraApiClient> m_api;
    CandidateResolver m_resolver;

    QThreadPool m_encodePool;
    std::shared_ptr<QMutex> m_copyMutex = std::make_shared<QMutex>();
    QList<ExportJob> m_jobs;
    QHash<QString, BatchTracker> m_batches;
    QSet<QString> m_reservedDestPaths;
    quint64 m_nextJobSeq = 1;
    quint64 m_nextBatchSeq = 1;

    QVariantList m_removableDrives;
    qint64 m_destFreeBytes = -1;
    bool m_destIsRemovable = false;
    QString m_destFsType;
    QString m_destLabel;
};
