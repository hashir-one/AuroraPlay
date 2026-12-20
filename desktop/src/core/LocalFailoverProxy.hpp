#pragma once

#include <QHash>
#include <QMutex>
#include <QObject>
#include <QStringList>
#include <QThread>
#include <QUrl>
#include <atomic>

class ProxyServerWorker;

class LocalFailoverProxy : public QObject {
    Q_OBJECT
    Q_PROPERTY(int port READ port NOTIFY proxyStarted)
    Q_PROPERTY(QString activeNode READ activeNode NOTIFY telemetryChanged)
    Q_PROPERTY(double throughputMbps READ throughputMbps NOTIFY telemetryChanged)

public:
    explicit LocalFailoverProxy(QObject* parent = nullptr);
    ~LocalFailoverProxy() override;

    bool start();
    void stop();

    int port() const { return m_port.load(); }
    QString baseUrl() const { return QStringLiteral("http://127.0.0.1:%1").arg(port()); }
    QString activeNode() const;
    double throughputMbps() const;

    void setMirrorNodes(const QStringList& tier1, const QStringList& overflow, const QStringList& fallbackMirrors);
    QStringList allMirrorRoots() const;
    QVariantMap mirrorHealthSnapshot() const;

    QString registerStream(const QString& streamUrl, const QStringList& extraMirrors = QStringList(), const QString& fileNameHint = QString());
    QString registerOfflineFile(const QString& localFilePath);
    Q_INVOKABLE void prefetchStream(const QString& proxyOrOriginalUrl, qint64 maxBytes = 2097152);

    Q_INVOKABLE QString switchToNextMirror();

    static QString rewriteUrlToMirror(const QString& originalUrl, const QString& mirrorBaseUrl);
    static bool parseHttpRange(const QString& rangeHeader, qint64* startOut, qint64* endOut, bool* hasEndOut);
    static bool parseContentRange(const QString& contentRangeHeader, qint64* startOut, qint64* endOut, qint64* totalSizeOut);

signals:
    void proxyStarted();
    void telemetryChanged();

private:
    friend class ProxyServerWorker;

    struct StreamEntry {
        QString originalUrl;
        QStringList extraMirrors;
        QStringList candidateUrls;
        QString fileName;
        bool isOffline = false;
        QString localPath;
    };

    struct MirrorHealthStat {
        double ewmaMbps = 0.0;
        double ewmaTtfbMs = 0.0;
        int consecutiveFailures = 0;
        qint64 cooldownUntilMs = 0;
    };

    struct PrefetchSlot {
        qint64 startOffset = 0;
        qint64 totalSize = -1;
        QString contentType;
        QByteArray data;
        qint64 touchedMs = 0;
    };

    bool lookupEntry(const QString& key, StreamEntry* out) const;
    QStringList buildCandidateUrls(const QString& primaryUrl, const QStringList& extras) const;
    void recordTelemetry(const QString& host, qint64 deltaBytes, qint64 elapsedMs);
    void recordMirrorOutcome(const QString& host, bool ok, qint64 ttfbMs);
    bool takePrefetchWindow(const QString& key, qint64 requestStart, PrefetchSlot* out) const;
    void storePrefetchWindow(const QString& key, qint64 startOffset, qint64 totalSize, const QString& contentType, const QByteArray& data);

    QThread m_workerThread;
    ProxyServerWorker* m_worker = nullptr;
    std::atomic<int> m_port{0};

    QStringList m_mirrorRoots;
    QHash<QString, StreamEntry> m_entries;
    QHash<QString, MirrorHealthStat> m_mirrorHealth;
    mutable QHash<QString, PrefetchSlot> m_prefetchCache;
    qint64 m_prefetchTotalBytes = 0;
    QString m_activeNode;
    double m_throughputMbps = 0.0;
    int m_preferredMirrorOffset = 0;
    bool m_manualMirrorPinned = false;
    mutable QMutex m_mu;
};
