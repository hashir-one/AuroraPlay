#pragma once

#include <QAbstractListModel>
#include <QMutex>
#include <QThread>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>
#include <memory>

class AppConfigStore;
class LocalFailoverProxy;
class DownloadWorker;
class DownloadTaskListModel;

class DownloadManager : public QObject {
    Q_OBJECT
    Q_PROPERTY(QVariantList items READ items NOTIFY itemsChanged)
    Q_PROPERTY(QAbstractListModel* tasksModel READ tasksModel CONSTANT)
    Q_PROPERTY(int activeCount READ activeCount NOTIFY itemsChanged)
    Q_PROPERTY(int completedCount READ completedCount NOTIFY itemsChanged)
    Q_PROPERTY(double offlineBytes READ offlineBytes NOTIFY itemsChanged)

public:
    explicit DownloadManager(AppConfigStore* config, LocalFailoverProxy* proxy, QObject* parent = nullptr);
    ~DownloadManager() override;

    QVariantList items() const;
    QAbstractListModel* tasksModel() const;
    int activeCount() const;
    int completedCount() const;
    double offlineBytes() const;

    Q_INVOKABLE QString enqueue(qint64 titleId, int msgId, const QString& title, const QString& fileName,
                                const QString& qualityLabel, const QString& posterUrl,
                                const QString& downloadUrl, const QStringList& mirrors = QStringList());
    Q_INVOKABLE void pause(const QString& id);
    Q_INVOKABLE void resume(const QString& id);
    Q_INVOKABLE void cancelAndDelete(const QString& id);
    Q_INVOKABLE void revealInExplorer(const QString& id) const;
    Q_INVOKABLE QString completedPathForTitle(qint64 titleId, int msgId) const;

    // Pure chunk planning helper exposed for deterministic unit tests
    struct ByteSegment {
        qint64 start = 0;
        qint64 end = 0;
        qint64 downloaded = 0;
    };
    static QList<ByteSegment> planSegments(qint64 totalSize, int connections);
    static QString sanitizeFileName(const QString& raw);

signals:
    void itemsChanged();
    void downloadCompleted(const QString& id, const QString& localPath);

private:
    friend class DownloadTaskListModel;

    struct DownloadTask {
        QString id;
        qint64 titleId = 0;
        int msgId = 0;
        QString title;
        QString fileName;
        QString qualityLabel;
        QString posterUrl;
        QString downloadUrl;
        QStringList mirrors;
        QString localPath;
        QString status = QStringLiteral("queued"); // queued | downloading | paused | completed | failed
        QString error;
        qint64 totalBytes = 0;
        qint64 downloadedBytes = 0;
        double speedBps = 0.0;
        bool supportsRange = false;
        QList<ByteSegment> segments;
    };

    void startDownload(int idx, bool refreshMirrors = false);
    void loadState();
    void scheduleSaveState(bool immediate = false);
    void writeStateSync() const;
    QByteArray serializeStateJson() const;
    int indexById(const QString& id) const;

    AppConfigStore* m_config = nullptr;
    LocalFailoverProxy* m_proxy = nullptr;
    QThread m_workerThread;
    DownloadWorker* m_worker = nullptr;
    DownloadTaskListModel* m_tasksModel = nullptr;
    QList<DownloadTask> m_tasks;
    struct SpeedTracker {
        qint64 lastTickBytes = 0;
        qint64 lastTickMs = 0;
    };
    QHash<QString, SpeedTracker> m_speedTrackers;
    QTimer m_tickTimer;
    QTimer m_saveDebounceTimer;
    qint64 m_lastPersistMs = 0;
};
