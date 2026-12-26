#pragma once

#include <QHash>
#include <QMutex>
#include <QObject>
#include <QSet>
#include <QStringList>
#include <QThread>
#include <QUrl>
#include <atomic>

class ProxyServerWorker;

class LocalFailoverProxy : public QObject {
    Q_OBJECT
    Q_PROPERTY(int port READ port NOTIFY proxyStarted)
    Q_PROPERTY(QString activeNode READ activeNode NOTIFY telemetryChanged)
    Q_PROPERTY(QString activeNodes READ activeNodes NOTIFY telemetryChanged)
    Q_PROPERTY(int activeNodeCount READ activeNodeCount NOTIFY telemetryChanged)
    Q_PROPERTY(QString activeRouteKind READ activeRouteKind NOTIFY telemetryChanged)
    Q_PROPERTY(double throughputMbps READ throughputMbps NOTIFY telemetryChanged)
    Q_PROPERTY(QString clusterMode READ clusterMode WRITE setClusterMode NOTIFY telemetryChanged)

public:
    static constexpr qint64 kChunkBytes = 2LL * 1024LL * 1024LL;
    static constexpr qint64 kProbeMaxBytes = 512LL * 1024LL;
    static constexpr int kPrefetchAheadChunks = 4;
    static constexpr qint64 kBackpressureBytes = 2LL * 1024LL * 1024LL;
    static constexpr qint64 kRamCacheMaxBytes = 32LL * 1024LL * 1024LL;
    static constexpr int kHedgeDelayMs = 1800;
    static constexpr int kSoloTier1HedgeDelayMs = 2600;

    explicit LocalFailoverProxy(QObject* parent = nullptr);
    ~LocalFailoverProxy() override;

    bool start();
    void stop();

    int port() const { return m_port.load(); }
    QString baseUrl() const { return QStringLiteral("http://127.0.0.1:%1").arg(port()); }
    QString activeNode() const;
    QString activeNodes() const;
    int activeNodeCount() const;
    QString activeRouteKind() const;
    double throughputMbps() const;
    QString clusterMode() const;
    Q_INVOKABLE void setClusterMode(const QString& mode);
    Q_INVOKABLE void clearManualMirrorOverride();

    void setMirrorNodes(const QStringList& tier1, const QStringList& overflow, const QStringList& fallbackMirrors);
    void ingestStreamMirrorHeaders(const QString& tier1Hdr, const QString& overflowHdr, const QString& allHdr);
    QStringList allMirrorRoots() const;
    QVariantMap mirrorHealthSnapshot() const;

    QString registerStream(const QString& streamUrl, const QStringList& extraMirrors = QStringList(), const QString& fileNameHint = QString());
    QString registerStreamWithPersonal(const QString& streamUrl, const QString& personalUrl, const QString& routingMode,
                                       const QStringList& extraMirrors = QStringList(), const QString& fileNameHint = QString());
    QString registerOfflineFile(const QString& localFilePath);
    Q_INVOKABLE void prefetchStream(const QString& proxyOrOriginalUrl, qint64 maxBytes = 2097152);

    Q_INVOKABLE QString switchToNextMirror();

    static QString normalizeOriginRoot(const QString& rawUrl);
    static QString rewriteUrlToMirror(const QString& originalUrl, const QString& mirrorBaseUrl);
    static QString rewriteUrlToOrigin(const QString& originalUrl, const QString& targetBaseUrl, bool isCoordinatorOrigin);
    static bool parseHttpRange(const QString& rangeHeader, qint64* startOut, qint64* endOut, bool* hasEndOut);
    static bool parseContentRange(const QString& contentRangeHeader, qint64* startOut, qint64* endOut, qint64* totalSizeOut);

signals:
    void proxyStarted();
    void telemetryChanged();

private:
    friend class ProxyServerWorker;
    friend class StreamTransferSession;

    struct StreamEntry {
        QString originalUrl;
        QString personalStreamUrl;
        QString personalOrigin;
        QString routingMode = QStringLiteral("auto"); // "auto" | "strict" | "server"
        QStringList extraMirrors;
        QStringList candidateUrls;
        QString fileName;
        bool isOffline = false;
        QString localPath;
    };

    struct MirrorHealthStat {
        bool healthy = true;
        int inflightChunks = 0;
        double ewmaMbps = 0.0;
        double ewmaTtfbMs = 0.0;
        int consecutiveFailures = 0;
        int consecutiveHedgeLosses = 0;
        qint64 cooldownUntilMs = 0;
        int recentDispatches = 0;
        qint64 lastDispatchedChunkMs = 0;
        qint64 lastActiveMs = 0;
    };

    struct PrefetchSlot {
        QString streamKey;
        qint64 startOffset = 0;
        qint64 totalSize = -1;
        QString contentType;
        QByteArray data;
        qint64 touchedMs = 0;
    };

    bool lookupEntry(const QString& key, StreamEntry* out) const;
    qint64 knownTotalSize(const QString& key) const;
    void setKnownTotalSize(const QString& key, qint64 totalSize);
    bool isCoordinatorOrigin(const QString& originRoot, const StreamEntry& entry) const;
    QStringList buildCandidateUrls(const QString& primaryUrl, const QStringList& extras) const;
    QString selectNodeForChunk(const StreamEntry& entry, const QSet<QString>& excludeOrigins, bool isHedge, int* healthyTier1CountOut = nullptr);
    void acquireInflight(const QString& originRoot);
    void releaseInflight(const QString& originRoot);
    void recordTelemetry(const QString& originRoot, qint64 deltaBytes, qint64 elapsedMs);
    void recordMirrorOutcome(const QString& originRoot, bool ok, qint64 ttfbMs);
    void recordHedgeLoss(const QString& originRoot);
    bool takePrefetchWindow(const QString& key, qint64 requestStart, PrefetchSlot* out) const;
    void storePrefetchWindow(const QString& key, qint64 startOffset, qint64 totalSize, const QString& contentType, const QByteArray& data);
    void recomputeActiveNodesLocked();

    QThread m_workerThread;
    ProxyServerWorker* m_worker = nullptr;
    std::atomic<int> m_port{0};

    QStringList m_tier1Roots;
    QStringList m_overflowRoots;
    QStringList m_fallbackRoots;
    QStringList m_mirrorRoots;
    QHash<QString, StreamEntry> m_entries;
    QHash<QString, qint64> m_knownTotalSizes;
    QHash<QString, MirrorHealthStat> m_mirrorHealth;
    mutable QHash<QString, PrefetchSlot> m_prefetchCache;
    qint64 m_prefetchTotalBytes = 0;
    QString m_activeNode;
    QString m_activeNodes;
    int m_activeNodeCount = 0;
    QString m_activeRouteKind = QStringLiteral("cluster");
    QString m_personalActiveOrigin;
    double m_throughputMbps = 0.0;
    QString m_clusterMode = QStringLiteral("balanced");
    int m_preferredMirrorOffset = 0;
    int m_totalRecentDispatches = 0;
    mutable QMutex m_mu;
};
