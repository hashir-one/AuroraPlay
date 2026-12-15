#pragma once

#include <QHash>
#include <QMutex>
#include <QNetworkAccessManager>
#include <QObject>
#include <QStringList>
#include <QTcpServer>
#include <QUrl>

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

    int port() const { return m_server.serverPort(); }
    QString baseUrl() const { return QStringLiteral("http://127.0.0.1:%1").arg(port()); }
    QString activeNode() const { return m_activeNode; }
    double throughputMbps() const { return m_throughputMbps; }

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

private slots:
    void onNewConnection();

private:
    struct StreamEntry {
        QString originalUrl;
        QStringList candidateUrls;
        QString fileName;
        bool isOffline = false;
        QString localPath;
    };

    void handleClientRequest(class QTcpSocket* socket, const QByteArray& rawRequest);
    void serveOfflineFile(QTcpSocket* socket, const QString& method, const QString& rangeHdr, const StreamEntry& entry);
    void proxyUpstreamStream(QTcpSocket* socket, const QString& method, const QString& rangeHdr, const QStringList& candidates, int candidateIdx, qint64 startOffset, qint64 endOffset, bool hasEnd, bool headersSent, qint64 bytesForwarded, qint64 expectedRemaining);
    QStringList buildCandidateUrls(const QString& primaryUrl, const QStringList& extras) const;
    void recordTelemetry(const QString& host, qint64 deltaBytes, qint64 elapsedMs);

    QTcpServer m_server;
    QNetworkAccessManager m_nam;
    QStringList m_mirrorRoots;
    QHash<QString, StreamEntry> m_entries;
    QString m_activeNode;
    double m_throughputMbps = 0.0;
    int m_preferredMirrorOffset = 0;
    mutable QMutex m_mu;
};
