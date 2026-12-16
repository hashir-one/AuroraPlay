#pragma once

#include <QCache>
#include <QImage>
#include <QMutex>
#include <QNetworkAccessManager>
#include <QQuickAsyncImageProvider>
#include <QSize>
#include <QString>
#include <QThread>
#include <memory>

class ThumbNetworkWorker;
struct ThumbMemoryCache;

class ThumbnailImageProvider : public QQuickAsyncImageProvider {
public:
    explicit ThumbnailImageProvider(const QString& cacheDir);
    ~ThumbnailImageProvider() override;
    void setAuthContext(const QString& serverUrl, const QString& bearerToken);
    QQuickImageResponse* requestImageResponse(const QString& id, const QSize& requestedSize) override;

    // Helpers exposed cleanly for deterministic unit tests & memory diagnostics
    void insertInMemoryCacheForTest(const QString& decodedUrl, const QSize& requestedSize, const QImage& image);
    int memoryCacheCount() const;
    void clearMemoryCache();

private:
    static QString makeCacheKey(const QString& decodedUrl, const QSize& requestedSize);

    QString m_cacheDir;
    QMutex m_authMu;
    QString m_authHost;
    QString m_authToken;
    std::shared_ptr<ThumbMemoryCache> m_memCache;
    QThread m_workerThread;
    ThumbNetworkWorker* m_worker = nullptr;
};
