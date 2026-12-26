#include "core/ThumbnailImageProvider.hpp"

#include <QCache>
#include <QCryptographicHash>
#include <QDateTime>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QImageReader>
#include <QMutex>
#include <QMutexLocker>
#include <QNetworkReply>
#include <QNetworkRequest>
#include <QQueue>
#include <QRunnable>
#include <QSet>
#include <QThreadPool>
#include <QUrl>
#include <QUuid>
#include <algorithm>
#include <cstring>
#include <memory>

#ifdef Q_OS_WIN
#include <windows.h>
#include <wincodec.h>
#include <objbase.h>
#endif

struct ThumbMemoryCache {
    QMutex mu;
    // Budget in KB (~24 MB in-memory LRU cache of scaled QImages for instant scroll/search hits)
    QCache<QString, QImage> cache{24 * 1024};

    QImage lookup(const QString& key) {
        QMutexLocker lk(&mu);
        if (const QImage* hit = cache.object(key)) {
            return *hit;
        }
        return {};
    }

    void store(const QString& key, const QImage& img) {
        if (key.isEmpty() || img.isNull()) return;
        const int costKb = qMax(1, static_cast<int>(img.sizeInBytes() / 1024));
        QMutexLocker lk(&mu);
        cache.insert(key, new QImage(img), costKb);
    }

    int count() {
        QMutexLocker lk(&mu);
        return cache.count();
    }

    void clear() {
        QMutexLocker lk(&mu);
        cache.clear();
    }
};

namespace {
struct ThumbResponseBridge {
    QMutex mu;
    QObject* target = nullptr;
    bool cancelled = false;
    QImage image;
    QString error;
};

struct WorkerRef {
    QMutex mu;
    class ThumbNetworkWorker* worker = nullptr;
};

void deliverThumbResult(const std::shared_ptr<ThumbResponseBridge>& bridge,
                        const std::shared_ptr<ThumbMemoryCache>& memCache,
                        const QString& memKey,
                        const QImage& img,
                        const QString& err) {
    if (!img.isNull() && memCache && !memKey.isEmpty()) {
        memCache->store(memKey, img);
    }
    if (!bridge) return;
    QMutexLocker lk(&bridge->mu);
    if (bridge->cancelled || !bridge->target) return;
    bridge->image = img;
    bridge->error = img.isNull() && err.isEmpty() ? QStringLiteral("Image decode failed") : err;
    QMetaObject::invokeMethod(bridge->target, "onWorkerDone", Qt::QueuedConnection);
}

#ifdef Q_OS_WIN
QImage decodeImageViaWic(const QByteArray& bytes) {
    if (bytes.isEmpty()) return {};
    const HRESULT coHr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    const bool didInit = (coHr == S_OK || coHr == S_FALSE);
    if (FAILED(coHr) && coHr != RPC_E_CHANGED_MODE) {
        return {};
    }

    QImage result;
    HGLOBAL hMem = GlobalAlloc(GMEM_MOVEABLE, static_cast<SIZE_T>(bytes.size()));
    if (hMem) {
        void* dst = GlobalLock(hMem);
        if (dst) {
            std::memcpy(dst, bytes.constData(), static_cast<size_t>(bytes.size()));
            GlobalUnlock(hMem);
        }
        IStream* stream = nullptr;
        if (SUCCEEDED(CreateStreamOnHGlobal(hMem, TRUE, &stream)) && stream) {
            IWICImagingFactory* factory = nullptr;
            if (SUCCEEDED(CoCreateInstance(CLSID_WICImagingFactory, nullptr, CLSCTX_INPROC_SERVER, IID_PPV_ARGS(&factory))) && factory) {
                IWICBitmapDecoder* decoder = nullptr;
                if (SUCCEEDED(factory->CreateDecoderFromStream(stream, nullptr, WICDecodeMetadataCacheOnDemand, &decoder)) && decoder) {
                    IWICBitmapFrameDecode* frame = nullptr;
                    if (SUCCEEDED(decoder->GetFrame(0, &frame)) && frame) {
                        IWICFormatConverter* conv = nullptr;
                        if (SUCCEEDED(factory->CreateFormatConverter(&conv)) && conv) {
                            if (SUCCEEDED(conv->Initialize(frame, GUID_WICPixelFormat32bppBGRA, WICBitmapDitherTypeNone, nullptr, 0.0, WICBitmapPaletteTypeCustom))) {
                                UINT w = 0, h = 0;
                                if (SUCCEEDED(conv->GetSize(&w, &h)) && w > 0 && h > 0 && w <= 8192 && h <= 8192) {
                                    QImage img(static_cast<int>(w), static_cast<int>(h), QImage::Format_ARGB32);
                                    if (!img.isNull()) {
                                        const UINT stride = static_cast<UINT>(img.bytesPerLine());
                                        const UINT bufSize = stride * h;
                                        if (SUCCEEDED(conv->CopyPixels(nullptr, stride, bufSize, img.bits()))) {
                                            result = std::move(img);
                                        }
                                    }
                                }
                            }
                            conv->Release();
                        }
                        frame->Release();
                    }
                    decoder->Release();
                }
                factory->Release();
            }
            stream->Release();
        } else {
            GlobalFree(hMem);
        }
    }
    if (didInit) CoUninitialize();
    return result;
}
#endif

QImage decodeAndScaleImage(const QByteArray& bytes, const QSize& requestedSize, QString* errOut) {
    if (bytes.isEmpty()) {
        if (errOut) *errOut = QStringLiteral("Empty image payload");
        return {};
    }
    const QByteArray head = bytes.left(64).trimmed().toLower();
    if (head.startsWith("<!doctype") || head.startsWith("<html")) {
        if (errOut) *errOut = QStringLiteral("Non-image HTML payload");
        return {};
    }
    QImage img;
    if (!img.loadFromData(bytes)) {
        if (bytes.size() >= 12 && bytes.startsWith("RIFF") && bytes.mid(8, 4) == "WEBP") {
            img.loadFromData(bytes, "WEBP");
        }
#ifdef Q_OS_WIN
        if (img.isNull()) {
            img = decodeImageViaWic(bytes);
        }
#endif
    }
    if (img.isNull()) {
        if (errOut) *errOut = QStringLiteral("Unsupported or corrupt image data");
        return {};
    }
    if (requestedSize.isValid() && (img.width() > requestedSize.width() * 2 || img.height() > requestedSize.height() * 2)) {
        img = img.scaled(requestedSize, Qt::KeepAspectRatio, Qt::SmoothTransformation);
    }
    return img;
}

void evictDiskCacheIfNeeded(const QString& cacheDir) {
    static QMutex s_evictMu;
    QMutexLocker lk(&s_evictMu);
    constexpr qint64 kMaxDiskBytes = 250LL * 1024LL * 1024LL;
    constexpr qint64 kTargetDiskBytes = 200LL * 1024LL * 1024LL;

    QDir dir(cacheDir);
    QFileInfoList files = dir.entryInfoList({QStringLiteral("*.img")}, QDir::Files | QDir::NoSymLinks);
    qint64 totalBytes = 0;
    for (const QFileInfo& fi : files) {
        totalBytes += fi.size();
    }
    if (totalBytes <= kMaxDiskBytes) {
        return;
    }

    auto touchTime = [](const QFileInfo& fi) -> qint64 {
        const QDateTime lm = fi.lastModified();
        const QDateTime lr = fi.lastRead();
        const QDateTime best = (lr.isValid() && (!lm.isValid() || lr > lm)) ? lr : lm;
        return best.isValid() ? best.toMSecsSinceEpoch() : 0;
    };

    std::sort(files.begin(), files.end(), [&touchTime](const QFileInfo& a, const QFileInfo& b) {
        return touchTime(a) < touchTime(b);
    });

    for (const QFileInfo& fi : files) {
        if (totalBytes <= kTargetDiskBytes) break;
        const qint64 sz = fi.size();
        if (QFile::remove(fi.absoluteFilePath())) {
            totalBytes -= sz;
        }
    }
}

void writeCacheAtomic(const QString& cacheDir, const QString& cachePath, const QByteArray& bytes) {
    if (bytes.isEmpty() || QFile::exists(cachePath)) return;
    QDir().mkpath(cacheDir);
    const QString tmpPath = cachePath + QStringLiteral(".tmp.") + QUuid::createUuid().toString(QUuid::Id128);
    QFile f(tmpPath);
    if (f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        const qint64 written = f.write(bytes);
        f.close();
        if (written == bytes.size()) {
            if (!QFile::rename(tmpPath, cachePath)) {
                QFile::remove(tmpPath);
            } else {
                evictDiskCacheIfNeeded(cacheDir);
            }
            return;
        }
        QFile::remove(tmpPath);
    }
}
} // namespace

class ThumbNetworkWorker : public QObject {
    Q_OBJECT
public:
    explicit ThumbNetworkWorker(const QString& cacheDir, std::shared_ptr<ThumbMemoryCache> memCache)
        : m_cacheDir(cacheDir), m_memCache(std::move(memCache)), m_selfRef(std::make_shared<WorkerRef>()) {
        m_selfRef->worker = this;
    }

    ~ThumbNetworkWorker() override {
        if (m_selfRef) {
            QMutexLocker lk(&m_selfRef->mu);
            m_selfRef->worker = nullptr;
        }
    }

    void enqueueFetch(const QString& url, const QString& cachePath, const QString& memKey,
                      const QSize& requestedSize, const QString& authHost, const QString& authToken,
                      const std::shared_ptr<ThumbResponseBridge>& bridge) {
        PendingReq item{url, cachePath, memKey, requestedSize, authHost, authToken, bridge};
        auto selfRef = m_selfRef;
        auto memCache = m_memCache;
        QMetaObject::invokeMethod(this, [this, selfRef, memCache, item]() {
            if (m_shuttingDown || !item.bridge) return;
            {
                QMutexLocker lk(&item.bridge->mu);
                if (item.bridge->cancelled) return;
            }
            if (memCache) {
                const QImage memHit = memCache->lookup(item.memKey);
                if (!memHit.isNull()) {
                    deliverThumbResult(item.bridge, nullptr, QString(), memHit, QString());
                    return;
                }
            }
            // Check disk cache on worker/pool next
            if (QFile::exists(item.cachePath)) {
                QThreadPool::globalInstance()->start([selfRef, memCache, item]() {
                    {
                        QMutexLocker lk(&item.bridge->mu);
                        if (item.bridge->cancelled) return;
                    }
                    QImageReader reader(item.cachePath);
                    reader.setAutoTransform(true);
                    if (item.requestedSize.isValid()) {
                        const QSize orig = reader.size();
                        if (orig.isValid()) {
                            reader.setScaledSize(orig.scaled(item.requestedSize, Qt::KeepAspectRatio));
                        } else {
                            reader.setScaledSize(item.requestedSize);
                        }
                    }
                    QImage cached = reader.read();
                    if (cached.isNull()) {
                        QFile f(item.cachePath);
                        if (f.open(QIODevice::ReadOnly)) {
                            const QByteArray raw = f.readAll();
                            cached = decodeAndScaleImage(raw, item.requestedSize, nullptr);
                        }
                    }
                    if (!cached.isNull()) {
                        deliverThumbResult(item.bridge, memCache, item.memKey, cached, QString());
                        return;
                    }
                    QFile::remove(item.cachePath);
                    if (selfRef) {
                        QMutexLocker lk(&selfRef->mu);
                        if (selfRef->worker) {
                            QMetaObject::invokeMethod(selfRef->worker, [w = selfRef->worker, item]() {
                                w->m_queue.enqueue(item);
                                w->drainQueue();
                            }, Qt::QueuedConnection);
                        }
                    }
                });
                return;
            }
            m_queue.enqueue(item);
            drainQueue();
        }, Qt::QueuedConnection);
    }

public slots:
    void shutdown() {
        m_shuttingDown = true;
        m_queue.clear();
        const QList<QNetworkReply*> active = m_activeReplies.values();
        m_activeReplies.clear();
        for (QNetworkReply* reply : active) {
            if (!reply) continue;
            QObject::disconnect(reply, nullptr, this, nullptr);
            if (reply->isRunning()) {
                reply->abort();
            }
            reply->deleteLater();
        }
        m_inFlight = 0;
    }

private:
    struct PendingReq {
        QString url;
        QString cachePath;
        QString memKey;
        QSize requestedSize;
        QString authHost;
        QString authToken;
        std::shared_ptr<ThumbResponseBridge> bridge;
    };

    static constexpr int kMaxConcurrent = 6;

    void drainQueue() {
        if (m_shuttingDown) return;
        if (!m_nam) {
            m_nam = new QNetworkAccessManager(this);
            m_nam->setTransferTimeout(8000);
        }
        while (!m_shuttingDown && m_inFlight < kMaxConcurrent && !m_queue.isEmpty()) {
            PendingReq item = m_queue.dequeue();
            if (!item.bridge) continue;
            {
                QMutexLocker lk(&item.bridge->mu);
                if (item.bridge->cancelled) continue;
            }
            startNetworkFetch(item);
        }
    }

    void startNetworkFetch(const PendingReq& item) {
        ++m_inFlight;
        const QUrl targetUrl(item.url);
        QNetworkRequest req{targetUrl};
        req.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::NoLessSafeRedirectPolicy);
        req.setMaximumRedirectsAllowed(4);
        req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));
        req.setRawHeader("Accept", "image/png, image/jpeg, image/webp, image/*;q=0.8");
        if (!item.authHost.isEmpty() && !item.authToken.isEmpty() &&
            targetUrl.host().compare(item.authHost, Qt::CaseInsensitive) == 0) {
            req.setRawHeader("Authorization", "Bearer " + item.authToken.toUtf8());
        }

        QNetworkReply* reply = m_nam->get(req);
        m_activeReplies.insert(reply);
        connect(reply, &QNetworkReply::finished, this, [this, reply, item]() {
            m_activeReplies.remove(reply);
            --m_inFlight;
            QByteArray data;
            QString err;
            if (m_shuttingDown) {
                reply->deleteLater();
                return;
            }
            if (reply->error() == QNetworkReply::NoError) {
                if (reply->isOpen() && reply->isReadable()) {
                    data = reply->readAll();
                }
                if (data.isEmpty()) {
                    err = QStringLiteral("Empty response body");
                }
            } else {
                err = reply->errorString();
            }
            reply->deleteLater();
            drainQueue();

            if (!item.bridge) return;
            {
                QMutexLocker lk(&item.bridge->mu);
                if (item.bridge->cancelled) return;
            }

            if (!err.isEmpty()) {
                deliverThumbResult(item.bridge, m_memCache, item.memKey, QImage(), err);
                return;
            }

            const QString cacheDir = m_cacheDir;
            auto memCache = m_memCache;
            QThreadPool::globalInstance()->start([cacheDir, memCache, item, data]() {
                {
                    QMutexLocker lk(&item.bridge->mu);
                    if (item.bridge->cancelled) return;
                }
                QString decErr;
                const QImage img = decodeAndScaleImage(data, item.requestedSize, &decErr);
                if (!img.isNull()) {
                    writeCacheAtomic(cacheDir, item.cachePath, data);
                }
                deliverThumbResult(item.bridge, memCache, item.memKey, img, decErr);
            });
        });
    }

    QString m_cacheDir;
    std::shared_ptr<ThumbMemoryCache> m_memCache;
    std::shared_ptr<WorkerRef> m_selfRef;
    QNetworkAccessManager* m_nam = nullptr;
    QQueue<PendingReq> m_queue;
    QSet<QNetworkReply*> m_activeReplies;
    int m_inFlight = 0;
    bool m_shuttingDown = false;
};

namespace {
class CachedThumbResponse : public QQuickImageResponse {
    Q_OBJECT
public:
    CachedThumbResponse(const QString& decodedUrl, const QString& cacheDir, const QString& memKey,
                        const QSize& requestedSize, const QString& authHost, const QString& authToken,
                        ThumbNetworkWorker* worker, const std::shared_ptr<ThumbMemoryCache>& memCache)
        : m_bridge(std::make_shared<ThumbResponseBridge>()) {
        {
            QMutexLocker lk(&m_bridge->mu);
            m_bridge->target = this;
        }
        if (decodedUrl.isEmpty() || (!decodedUrl.startsWith(QStringLiteral("http://"), Qt::CaseInsensitive) &&
                                     !decodedUrl.startsWith(QStringLiteral("https://"), Qt::CaseInsensitive))) {
            m_err = QStringLiteral("Empty or non-HTTP thumbnail URL");
            QMetaObject::invokeMethod(this, &QQuickImageResponse::finished, Qt::QueuedConnection);
            return;
        }
        if (memCache) {
            const QImage hit = memCache->lookup(memKey);
            if (!hit.isNull()) {
                m_image = hit;
                QMetaObject::invokeMethod(this, [this]() {
                    if (!m_emitted) {
                        m_emitted = true;
                        emit finished();
                    }
                }, Qt::QueuedConnection);
                return;
            }
        }
        if (!worker) {
            m_err = QStringLiteral("Thumbnail worker unavailable");
            QMetaObject::invokeMethod(this, &QQuickImageResponse::finished, Qt::QueuedConnection);
            return;
        }

        const QByteArray key = QCryptographicHash::hash(decodedUrl.toUtf8(), QCryptographicHash::Sha256).toHex();
        const QString cachePath = QDir(cacheDir).filePath(QString::fromLatin1(key) + QStringLiteral(".img"));
        worker->enqueueFetch(decodedUrl, cachePath, memKey, requestedSize, authHost, authToken, m_bridge);
    }

    ~CachedThumbResponse() override {
        if (m_bridge) {
            QMutexLocker lk(&m_bridge->mu);
            m_bridge->cancelled = true;
            m_bridge->target = nullptr;
        }
    }

    Q_INVOKABLE void onWorkerDone() {
        if (m_emitted) return;
        m_emitted = true;
        if (m_bridge) {
            QMutexLocker lk(&m_bridge->mu);
            if (!m_bridge->cancelled) {
                m_image = m_bridge->image;
                m_err = m_bridge->error;
            } else {
                m_image = QImage();
                m_err = QStringLiteral("Cancelled");
            }
        }
        emit finished();
    }

    QQuickTextureFactory* textureFactory() const override {
        return QQuickTextureFactory::textureFactoryForImage(m_image);
    }

    QString errorString() const override { return m_err; }

    void cancel() override {
        if (m_bridge) {
            QMutexLocker lk(&m_bridge->mu);
            m_bridge->cancelled = true;
            m_bridge->target = nullptr;
        }
        QMetaObject::invokeMethod(this, [this]() {
            if (!m_emitted) {
                m_emitted = true;
                emit finished();
            }
        }, Qt::QueuedConnection);
    }

private:
    std::shared_ptr<ThumbResponseBridge> m_bridge;
    QImage m_image;
    QString m_err;
    bool m_emitted = false;
};
} // namespace

ThumbnailImageProvider::ThumbnailImageProvider(const QString& cacheDir)
    : m_cacheDir(cacheDir), m_memCache(std::make_shared<ThumbMemoryCache>()) {
    QDir().mkpath(m_cacheDir);
    (void)QImageReader::supportedImageFormats();
    m_worker = new ThumbNetworkWorker(m_cacheDir, m_memCache);
    m_worker->moveToThread(&m_workerThread);
    connect(&m_workerThread, &QThread::finished, m_worker, &QObject::deleteLater);
    m_workerThread.start();
}

ThumbnailImageProvider::~ThumbnailImageProvider() {
    if (m_worker && m_workerThread.isRunning()) {
        QMetaObject::invokeMethod(m_worker, "shutdown", Qt::BlockingQueuedConnection);
        m_workerThread.quit();
        m_workerThread.wait(3000);
    } else if (m_workerThread.isRunning()) {
        m_workerThread.quit();
        m_workerThread.wait(3000);
    }
}

void ThumbnailImageProvider::setAuthContext(const QString& serverUrl, const QString& bearerToken) {
    QMutexLocker lk(&m_authMu);
    m_authHost = QUrl(serverUrl.trimmed()).host();
    m_authToken = bearerToken.trimmed();
}

QString ThumbnailImageProvider::makeCacheKey(const QString& decodedUrl, const QSize& requestedSize) {
    const QByteArray urlHash = QCryptographicHash::hash(decodedUrl.toUtf8(), QCryptographicHash::Sha256).toHex();
    const int w = requestedSize.isValid() ? requestedSize.width() : 0;
    const int h = requestedSize.isValid() ? requestedSize.height() : 0;
    return QString::fromLatin1(urlHash) + QStringLiteral("@%1x%2").arg(w).arg(h);
}

void ThumbnailImageProvider::insertInMemoryCacheForTest(const QString& decodedUrl, const QSize& requestedSize, const QImage& image) {
    if (m_memCache) {
        m_memCache->store(makeCacheKey(decodedUrl.trimmed(), requestedSize), image);
    }
}

int ThumbnailImageProvider::memoryCacheCount() const {
    return m_memCache ? m_memCache->count() : 0;
}

void ThumbnailImageProvider::clearMemoryCache() {
    if (m_memCache) m_memCache->clear();
}

QQuickImageResponse* ThumbnailImageProvider::requestImageResponse(const QString& id, const QSize& requestedSize) {
    QString host, tok;
    {
        QMutexLocker lk(&m_authMu);
        host = m_authHost;
        tok = m_authToken;
    }
    const QString decoded = QUrl::fromPercentEncoding(id.toUtf8()).trimmed();
    const QString memKey = makeCacheKey(decoded, requestedSize);
    return new CachedThumbResponse(decoded, m_cacheDir, memKey, requestedSize, host, tok, m_worker, m_memCache);
}

#include "ThumbnailImageProvider.moc"
