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

    QString registerStream(const QString& streamUrl, const QStringList& extraMirrors = QStringList(), const QString& fileNameHint = QString());
    QString registerOfflineFile(const QString& localFilePath);

    Q_INVOKABLE QString switchToNextMirror();

    static QString rewriteUrlToMirror(const QString& originalUrl, const QString& mirrorBaseUrl);
    static bool parseHttpRange(const QString& rangeHeader, qint64* startOut, qint64* endOut, bool* hasEndOut);

signals:
    void proxyStarted();
    void telemetryChanged();

private:
    friend class ProxyServerWorker;

    struct StreamEntry {
        QString originalUrl;
        QStringList candidateUrls;
        QString fileName;
        bool isOffline = false;
        QString localPath;
    };

    bool lookupEntry(const QString& key, StreamEntry* out) const;
    QStringList buildCandidateUrls(const QString& primaryUrl, const QStringList& extras) const;
    void recordTelemetry(const QString& host, qint64 deltaBytes, qint64 elapsedMs);

    QThread m_workerThread;
    ProxyServerWorker* m_worker = nullptr;
    std::atomic<int> m_port{0};

    QStringList m_mirrorRoots;
    QHash<QString, StreamEntry> m_entries;
    QString m_activeNode;
    double m_throughputMbps = 0.0;
    int m_preferredMirrorOffset = 0;
    mutable QMutex m_mu;
};
