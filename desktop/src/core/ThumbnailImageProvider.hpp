#pragma once

#include <QMutex>
#include <QNetworkAccessManager>
#include <QQuickAsyncImageProvider>
#include <QString>
#include <QThread>

class ThumbNetworkWorker;

class ThumbnailImageProvider : public QQuickAsyncImageProvider {
public:
    explicit ThumbnailImageProvider(const QString& cacheDir);
    ~ThumbnailImageProvider() override;
    void setAuthContext(const QString& serverUrl, const QString& bearerToken);
    QQuickImageResponse* requestImageResponse(const QString& id, const QSize& requestedSize) override;

private:
    QString m_cacheDir;
    QMutex m_authMu;
    QString m_authHost;
    QString m_authToken;
    QThread m_workerThread;
    ThumbNetworkWorker* m_worker = nullptr;
};
