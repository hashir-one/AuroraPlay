#include "player/MpvVideoItem.hpp"

#include <QMetaObject>
#include <QOpenGLContext>
#include <QOpenGLFramebufferObject>
#include <QOpenGLFramebufferObjectFormat>
#include <QOpenGLFunctions>
#include <QQuickOpenGLUtils>
#include <QQuickWindow>
#include <QUrl>

#ifdef Q_OS_WIN
#include <windows.h>
#endif

namespace {
void* mpvGetProcAddress(void* /*ctx*/, const char* name) {
    QOpenGLContext* glctx = QOpenGLContext::currentContext();
    if (!glctx) return nullptr;
    QFunctionPointer ptr = glctx->getProcAddress(QByteArray(name));
    if (ptr) return reinterpret_cast<void*>(ptr);
#ifdef Q_OS_WIN
    static HMODULE glMod = GetModuleHandleW(L"opengl32.dll");
    if (glMod) {
        return reinterpret_cast<void*>(GetProcAddress(glMod, name));
    }
#endif
    return nullptr;
}

struct MpvCallbackCtx {
    MpvVideoItem* item = nullptr;
    std::shared_ptr<std::atomic<bool>> alive;
};

void onMpvWakeupCallback(void* ctx) {
    auto* cb = static_cast<MpvCallbackCtx*>(ctx);
    if (!cb || !cb->alive || !cb->alive->load()) return;
    auto alive = cb->alive;
    MpvVideoItem* item = cb->item;
    QMetaObject::invokeMethod(item, [item, alive]() {
        if (alive && alive->load()) item->onMpvEvents();
    }, Qt::QueuedConnection);
}

void onMpvRenderUpdateCallback(void* ctx) {
    auto* cb = static_cast<MpvCallbackCtx*>(ctx);
    if (!cb || !cb->alive || !cb->alive->load()) return;
    auto alive = cb->alive;
    MpvVideoItem* item = cb->item;
    QMetaObject::invokeMethod(item, [item, alive]() {
        if (alive && alive->load()) item->update();
    }, Qt::QueuedConnection);
}
} // namespace

class MpvRenderer : public QQuickFramebufferObject::Renderer {
public:
    explicit MpvRenderer(const MpvVideoItem* item)
        : m_item(const_cast<MpvVideoItem*>(item)),
          m_api(loadMpvApi()),
          m_session(item ? item->m_session : nullptr),
          m_alive(item ? item->m_alive : nullptr),
          m_renderActive(item ? item->m_renderActive : nullptr) {}

    ~MpvRenderer() override {
        if (m_renderCtx && m_api.render_context_free) {
            m_api.render_context_set_update_callback(m_renderCtx, nullptr, nullptr);
            m_api.render_context_free(m_renderCtx);
            m_renderCtx = nullptr;
        }
        delete m_renderCbCtx;
        m_renderCbCtx = nullptr;
    }

    QOpenGLFramebufferObject* createFramebufferObject(const QSize& size) override {
        if (!m_renderCtx && m_session && m_session->handle && m_api.loaded) {
            mpv_opengl_init_params glInit{mpvGetProcAddress, nullptr};
            mpv_render_param params[] = {
                {MPV_RENDER_PARAM_API_TYPE, const_cast<char*>(MPV_RENDER_API_TYPE_OPENGL)},
                {MPV_RENDER_PARAM_OPENGL_INIT_PARAMS, &glInit},
                {MPV_RENDER_PARAM_INVALID, nullptr},
            };
            if (m_api.render_context_create(&m_renderCtx, m_session->handle, params) >= 0) {
                delete m_renderCbCtx;
                m_renderCbCtx = new MpvCallbackCtx{m_item, m_alive};
                m_api.render_context_set_update_callback(m_renderCtx, onMpvRenderUpdateCallback, m_renderCbCtx);
                if (m_alive && m_alive->load() && m_item) {
                    auto alive = m_alive;
                    MpvVideoItem* item = m_item;
                    QMetaObject::invokeMethod(item, [item, alive]() {
                        if (alive && alive->load()) item->onRendererReady();
                    }, Qt::QueuedConnection);
                }
            }
        }
        QOpenGLFramebufferObjectFormat fmt;
        return new QOpenGLFramebufferObject(size, fmt);
    }

    void synchronize(QQuickFramebufferObject* item) override {
        m_window = item ? item->window() : nullptr;
    }

    void render() override {
        QOpenGLFramebufferObject* fbo = framebufferObject();
        if (!fbo) return;
        if (!m_renderCtx || !m_api.render_context_render || !m_renderActive || !m_renderActive->load()) {
            if (QOpenGLContext* ctx = QOpenGLContext::currentContext()) {
                if (QOpenGLFunctions* fn = ctx->functions()) {
                    fn->glViewport(0, 0, fbo->width(), fbo->height());
                    fn->glClearColor(0.016f, 0.020f, 0.031f, 1.0f);
                    fn->glClear(GL_COLOR_BUFFER_BIT);
                }
            }
            QQuickOpenGLUtils::resetOpenGLState();
            return;
        }
        mpv_opengl_fbo mpvFbo{
            static_cast<int>(fbo->handle()),
            fbo->width(),
            fbo->height(),
            0,
        };
        int flipY = 0;
        mpv_render_param params[] = {
            {MPV_RENDER_PARAM_OPENGL_FBO, &mpvFbo},
            {MPV_RENDER_PARAM_FLIP_Y, &flipY},
            {MPV_RENDER_PARAM_INVALID, nullptr},
        };
        m_api.render_context_render(m_renderCtx, params);
        QQuickOpenGLUtils::resetOpenGLState();
    }

private:
    MpvVideoItem* m_item = nullptr;
    QQuickWindow* m_window = nullptr;
    MpvApiTable m_api;
    std::shared_ptr<MpvHandleOwner> m_session;
    std::shared_ptr<std::atomic<bool>> m_alive;
    std::shared_ptr<std::atomic<bool>> m_renderActive;
    MpvCallbackCtx* m_renderCbCtx = nullptr;
    mpv_render_context* m_renderCtx = nullptr;
};

MpvVideoItem::MpvVideoItem(QQuickItem* parent)
    : QQuickFramebufferObject(parent),
      m_api(loadMpvApi()),
      m_alive(std::make_shared<std::atomic<bool>>(true)),
      m_renderActive(std::make_shared<std::atomic<bool>>(false)) {
    // OpenGL FBO coordinates with libmpv flipY=0 match Qt 6 scene graph orientation when mirrorVertically=false.
    setMirrorVertically(false);
    setTextureFollowsItemSize(true);

    if (!m_api.loaded) {
        m_engineError = m_api.errorString;
        qWarning("[MPV] Init failed: %s", qPrintable(m_engineError));
        return;
    }

    mpv_handle* rawMpv = m_api.create();
    if (!rawMpv) {
        m_engineError = QStringLiteral("mpv_create() returned null.");
        qWarning("[MPV] %s", qPrintable(m_engineError));
        return;
    }

    m_api.set_option_string(rawMpv, "vo", "libmpv");
    m_api.set_option_string(rawMpv, "hwdec", "auto-copy");
    m_api.set_option_string(rawMpv, "keep-open", "no");
    m_api.set_option_string(rawMpv, "ytdl", "no");
    m_api.set_option_string(rawMpv, "cache", "yes");
    m_api.set_option_string(rawMpv, "demuxer-max-bytes", "67108864");
    m_api.set_option_string(rawMpv, "demuxer-max-back-bytes", "33554432");
    m_api.set_option_string(rawMpv, "network-timeout", "12");
    m_api.set_option_string(rawMpv, "tls-verify", "no");
    m_api.set_option_string(rawMpv, "sub-auto", "fuzzy");
    m_api.set_option_string(rawMpv, "osc", "no");
    m_api.set_option_string(rawMpv, "osd-level", "0");

    if (m_api.initialize(rawMpv) < 0) {
        m_api.terminate_destroy(rawMpv);
        m_engineError = QStringLiteral("mpv_initialize() failed.");
        qWarning("[MPV] %s", qPrintable(m_engineError));
        return;
    }

    m_session = std::make_shared<MpvHandleOwner>();
    m_session->api = m_api;
    m_session->handle = rawMpv;
    m_mpv = rawMpv;

    if (m_api.request_log_messages) {
        m_api.request_log_messages(m_mpv, "error");
    }

    auto* wakeupCtx = new MpvCallbackCtx{this, m_alive};
    m_wakeupCtx = wakeupCtx;
    m_api.set_wakeup_callback(m_mpv, onMpvWakeupCallback, wakeupCtx);
    m_api.observe_property(m_mpv, 0, "time-pos", MPV_FORMAT_DOUBLE);
    m_api.observe_property(m_mpv, 0, "duration", MPV_FORMAT_DOUBLE);
    m_api.observe_property(m_mpv, 0, "pause", MPV_FORMAT_FLAG);
    m_api.observe_property(m_mpv, 0, "paused-for-cache", MPV_FORMAT_FLAG);
    m_api.observe_property(m_mpv, 0, "aid", MPV_FORMAT_INT64);
    m_api.observe_property(m_mpv, 0, "sid", MPV_FORMAT_INT64);
    m_api.observe_property(m_mpv, 0, "track-list", MPV_FORMAT_NODE);
    m_api.observe_property(m_mpv, 0, "video-params/w", MPV_FORMAT_INT64);
    m_api.observe_property(m_mpv, 0, "video-params/h", MPV_FORMAT_INT64);
    m_api.observe_property(m_mpv, 0, "video-codec", MPV_FORMAT_STRING);
    m_api.observe_property(m_mpv, 0, "hwdec-current", MPV_FORMAT_STRING);

    m_progressTimer.setInterval(10000);
    connect(&m_progressTimer, &QTimer::timeout, this, [this]() {
        if (!m_paused && m_duration > 1.0 && m_position > 1.0) {
            emit progressReportDue(static_cast<qint64>(m_position * 1000.0),
                                   static_cast<qint64>(m_duration * 1000.0));
        }
    });
    m_progressTimer.start();
}

MpvVideoItem::~MpvVideoItem() {
    if (m_alive) m_alive->store(false);
    if (m_renderActive) m_renderActive->store(false);
    m_progressTimer.stop();
    if (m_mpv) {
        if (m_duration > 1.0 && m_position > 1.0) {
            emit progressReportDue(static_cast<qint64>(m_position * 1000.0),
                                   static_cast<qint64>(m_duration * 1000.0));
        }
        const char* stopCmd[] = {"stop", nullptr};
        m_api.command_async(m_mpv, 0, stopCmd);
        m_api.set_wakeup_callback(m_mpv, nullptr, nullptr);
        m_mpv = nullptr;
    }
    delete static_cast<MpvCallbackCtx*>(m_wakeupCtx);
    m_wakeupCtx = nullptr;
    m_session.reset(); // waits cleanly until any MpvRenderer destroys render_context first
}

QQuickFramebufferObject::Renderer* MpvVideoItem::createRenderer() const {
    return new MpvRenderer(this);
}

void MpvVideoItem::onRendererReady() {
    if (m_renderReady) return;
    m_renderReady = true;
    if (!m_deferredUrl.isEmpty()) {
        const QString u = m_deferredUrl;
        const QString ua = m_deferredUA;
        const QString ref = m_deferredRef;
        const bool isLive = m_deferredLive;
        m_deferredUrl.clear();
        m_deferredUA.clear();
        m_deferredRef.clear();
        m_deferredLive = false;
        issueLoadFile(u, ua, ref, isLive);
    }
}

void MpvVideoItem::loadMedia(const QString& url, double resumeSec, const QVariantList& sidecarSubtitles,
                             const QString& userAgent, const QString& referrer, bool isLive) {
    if (!m_mpv || url.trimmed().isEmpty()) return;

    if (m_renderActive) m_renderActive->store(false);
    m_pendingResumeSec = isLive ? 0.0 : (resumeSec > 1.0 ? resumeSec : 0.0);
    m_pendingSubtitles = isLive ? QVariantList{} : sidecarSubtitles;
    const bool wasPaused = m_paused;
    m_paused = false;
    m_position = 0.0;
    m_duration = 0.0;
    m_buffering = true;
    m_videoW = 0;
    m_videoH = 0;
    m_videoCodec.clear();
    m_hwdecCurrent.clear();
    m_audioTracks.clear();
    m_subtitleTracks.clear();
    m_videoInfo.clear();
    emit positionChanged();
    emit durationChanged();
    if (wasPaused) emit pausedChanged();
    emit bufferingChanged();
    emit tracksChanged();
    emit mediaMetadataChanged();
    update();

    if (!m_renderReady) {
        m_deferredUrl = url.trimmed();
        m_deferredUA = userAgent.trimmed();
        m_deferredRef = referrer.trimmed();
        m_deferredLive = isLive;
        return;
    }
    issueLoadFile(url, userAgent, referrer, isLive);
}

void MpvVideoItem::issueLoadFile(const QString& url, const QString& userAgent, const QString& referrer, bool isLive) {
    if (!m_mpv || url.trimmed().isEmpty()) return;

    const char* tlsOpt = "no";
    m_api.set_property_async(m_mpv, 0, "tls-verify", MPV_FORMAT_STRING, &tlsOpt);

    const char* keepOpenOpt = isLive ? "no" : "yes";
    m_api.set_property_async(m_mpv, 0, "keep-open", MPV_FORMAT_STRING, &keepOpenOpt);

    const QByteArray uaUtf8 = userAgent.trimmed().toUtf8();
    const char* uaOpt = uaUtf8.isEmpty() ? "AuroraPlayDesktop/1.0.0" : uaUtf8.constData();
    m_api.set_property_async(m_mpv, 0, "user-agent", MPV_FORMAT_STRING, &uaOpt);

    const QByteArray refUtf8 = referrer.trimmed().toUtf8();
    const char* refOpt = refUtf8.isEmpty() ? "" : refUtf8.constData();
    m_api.set_property_async(m_mpv, 0, "referrer", MPV_FORMAT_STRING, &refOpt);

    int flag = m_paused ? 1 : 0;
    m_api.set_property_async(m_mpv, 0, "pause", MPV_FORMAT_FLAG, &flag);

    const QByteArray urlUtf8 = url.trimmed().toUtf8();
    const char* cmd[] = {"loadfile", urlUtf8.constData(), "replace", nullptr};
    m_api.command_async(m_mpv, 0, cmd);
}

void MpvVideoItem::stopMedia() {
    if (m_renderActive) m_renderActive->store(false);
    m_pendingResumeSec = 0.0;
    m_pendingSubtitles.clear();
    m_deferredUrl.clear();
    m_deferredUA.clear();
    m_deferredRef.clear();
    m_deferredLive = false;

    if (m_mpv) {
        if (m_duration > 1.0 && m_position > 1.0) {
            emit progressReportDue(static_cast<qint64>(m_position * 1000.0),
                                   static_cast<qint64>(m_duration * 1000.0));
        }
        const char* cmd[] = {"stop", nullptr};
        m_api.command_async(m_mpv, 0, cmd);
    }

    m_position = 0.0;
    m_duration = 0.0;
    m_paused = true;
    m_buffering = false;
    m_videoW = 0;
    m_videoH = 0;
    m_videoCodec.clear();
    m_hwdecCurrent.clear();
    m_audioTracks.clear();
    m_subtitleTracks.clear();
    m_videoInfo.clear();
    emit positionChanged();
    emit durationChanged();
    emit pausedChanged();
    emit bufferingChanged();
    emit tracksChanged();
    emit mediaMetadataChanged();
    update();
}

void MpvVideoItem::togglePlayPause() {
    setPaused(!m_paused);
}

void MpvVideoItem::setPaused(bool pause) {
    if (!m_mpv) return;
    if (m_paused != pause) {
        m_paused = pause;
        emit pausedChanged();
    }
    int flag = pause ? 1 : 0;
    m_api.set_property_async(m_mpv, 0, "pause", MPV_FORMAT_FLAG, &flag);
    if (pause && m_duration > 1.0 && m_position > 1.0) {
        emit progressReportDue(static_cast<qint64>(m_position * 1000.0),
                               static_cast<qint64>(m_duration * 1000.0));
    }
}

void MpvVideoItem::seekAbsolute(double sec) {
    if (!m_mpv) return;
    double target = qMax(0.0, sec);
    m_api.set_property_async(m_mpv, 0, "time-pos", MPV_FORMAT_DOUBLE, &target);
}

void MpvVideoItem::seekRelative(double deltaSec) {
    if (!m_mpv) return;
    const QByteArray val = QByteArray::number(deltaSec, 'f', 2);
    const char* cmd[] = {"seek", val.constData(), "relative", nullptr};
    m_api.command_async(m_mpv, 0, cmd);
}

void MpvVideoItem::setVolume(double vol) {
    m_volume = qBound(0.0, vol, 150.0);
    if (m_mpv) {
        m_api.set_property_async(m_mpv, 0, "volume", MPV_FORMAT_DOUBLE, &m_volume);
    }
    emit volumeChanged();
}

void MpvVideoItem::setSpeed(double rate) {
    m_speed = qBound(0.25, rate, 3.0);
    if (m_mpv) {
        m_api.set_property_async(m_mpv, 0, "speed", MPV_FORMAT_DOUBLE, &m_speed);
    }
    emit speedChanged();
}

void MpvVideoItem::setAspectMode(const QString& mode) {
    QString norm = mode.trimmed().toLower();
    if (norm != QStringLiteral("fill") && norm != QStringLiteral("16:9")) {
        norm = QStringLiteral("fit");
    }
    m_aspectMode = norm;
    if (m_mpv) {
        double panscan = (norm == QStringLiteral("fill")) ? 1.0 : 0.0;
        m_api.set_property_async(m_mpv, 0, "panscan", MPV_FORMAT_DOUBLE, &panscan);
        const char* aspectStr = (norm == QStringLiteral("16:9")) ? "16:9" : "-1";
        m_api.set_property_async(m_mpv, 0, "video-aspect-override", MPV_FORMAT_STRING, &aspectStr);
    }
    emit aspectModeChanged();
}

void MpvVideoItem::cycleAspectMode() {
    if (m_aspectMode == QStringLiteral("fit")) setAspectMode(QStringLiteral("fill"));
    else if (m_aspectMode == QStringLiteral("fill")) setAspectMode(QStringLiteral("16:9"));
    else setAspectMode(QStringLiteral("fit"));
}

void MpvVideoItem::setAudioTrack(int id) {
    if (!m_mpv) return;
    int64_t val = id;
    m_api.set_property_async(m_mpv, 0, "aid", MPV_FORMAT_INT64, &val);
}

void MpvVideoItem::setSubtitleTrack(int id) {
    if (!m_mpv) return;
    if (id <= 0) {
        const char* noStr = "no";
        m_api.set_property_async(m_mpv, 0, "sid", MPV_FORMAT_STRING, &noStr);
    } else {
        int64_t val = id;
        m_api.set_property_async(m_mpv, 0, "sid", MPV_FORMAT_INT64, &val);
    }
}

void MpvVideoItem::addExternalSubtitle(const QString& url, const QString& title, const QString& lang) {
    if (!m_mpv || url.trimmed().isEmpty()) return;
    const QByteArray u = url.trimmed().toUtf8();
    const QByteArray t = title.trimmed().toUtf8();
    const QByteArray l = lang.trimmed().toUtf8();
    const char* cmd[] = {
        "sub-add",
        u.constData(),
        "auto",
        t.isEmpty() ? "" : t.constData(),
        l.isEmpty() ? "" : l.constData(),
        nullptr,
    };
    m_api.command_async(m_mpv, 0, cmd);
}

void MpvVideoItem::attachPendingSubtitles() {
    for (const QVariant& sv : m_pendingSubtitles) {
        const QVariantMap sm = sv.toMap();
        const QString sUrl = sm.value(QStringLiteral("stream_url")).toString();
        const QString lang = sm.value(QStringLiteral("language")).toString();
        const QString fname = sm.value(QStringLiteral("file_name")).toString();
        if (!sUrl.isEmpty()) {
            addExternalSubtitle(sUrl, fname, lang);
        }
    }
    m_pendingSubtitles.clear();
}

void MpvVideoItem::onMpvEvents() {
    if (!m_mpv) return;
    constexpr int kMaxEventsPerTick = 64;
    int processed = 0;
    while (processed < kMaxEventsPerTick) {
        mpv_event* ev = m_api.wait_event(m_mpv, 0);
        if (!ev || ev->event_id == MPV_EVENT_NONE) return;
        ++processed;
        switch (ev->event_id) {
        case MPV_EVENT_SHUTDOWN:
            return;
        case MPV_EVENT_PROPERTY_CHANGE:
            handlePropertyChange(static_cast<mpv_event_property*>(ev->data));
            break;
        case MPV_EVENT_FILE_LOADED: {
            if (m_renderActive) m_renderActive->store(true);
            int pauseFlag = m_paused ? 1 : 0;
            m_api.set_property_async(m_mpv, 0, "pause", MPV_FORMAT_FLAG, &pauseFlag);
            if (m_buffering) {
                m_buffering = false;
                emit bufferingChanged();
            }
            if (m_pendingResumeSec > 1.0) {
                seekAbsolute(m_pendingResumeSec);
                m_pendingResumeSec = 0.0;
            }
            attachPendingSubtitles();
            update();
            break;
        }
        case MPV_EVENT_VIDEO_RECONFIG:
        case MPV_EVENT_PLAYBACK_RESTART:
            if (m_renderActive) m_renderActive->store(true);
            if (m_buffering) {
                m_buffering = false;
                emit bufferingChanged();
            }
            update();
            break;
        case MPV_EVENT_END_FILE: {
            auto* ef = static_cast<mpv_event_end_file*>(ev->data);
            if (!ef) break;
            if (ef->reason == MPV_END_FILE_REASON_STOP || ef->reason == MPV_END_FILE_REASON_REDIRECT) {
                break;
            }
            if (m_buffering) {
                m_buffering = false;
                emit bufferingChanged();
            }
            const bool eof = (ef->reason == MPV_END_FILE_REASON_EOF);
            QString err;
            if (ef->reason == MPV_END_FILE_REASON_ERROR) {
                if (m_renderActive) m_renderActive->store(false);
                update();
                err = m_api.error_string ? QString::fromUtf8(m_api.error_string(ef->error)) : QStringLiteral("Playback error");
                qWarning("[MPV] Playback error: %s", qPrintable(err));
            }
            emit playbackFinished(eof, err);
            break;
        }
        case MPV_EVENT_LOG_MESSAGE: {
            auto* lm = static_cast<mpv_event_log_message*>(ev->data);
            if (lm && lm->text) {
                qWarning("[MPV:%s] %s", lm->prefix ? lm->prefix : "core", QString::fromUtf8(lm->text).trimmed().toUtf8().constData());
            }
            break;
        }
        default:
            break;
        }
    }
    if (m_alive && m_alive->load()) {
        auto alive = m_alive;
        QMetaObject::invokeMethod(this, [this, alive]() {
            if (alive && alive->load()) onMpvEvents();
        }, Qt::QueuedConnection);
    }
}

void MpvVideoItem::handlePropertyChange(mpv_event_property* prop) {
    if (!prop || !prop->name) return;
    const QByteArray name(prop->name);
    if (name == "time-pos" && prop->format == MPV_FORMAT_DOUBLE) {
        m_position = *static_cast<double*>(prop->data);
        emit positionChanged();
    } else if (name == "duration" && prop->format == MPV_FORMAT_DOUBLE) {
        m_duration = *static_cast<double*>(prop->data);
        emit durationChanged();
    } else if (name == "pause" && prop->format == MPV_FORMAT_FLAG) {
        const bool nextPaused = (*static_cast<int*>(prop->data)) != 0;
        if (m_paused != nextPaused) {
            m_paused = nextPaused;
            emit pausedChanged();
        }
    } else if (name == "paused-for-cache" && prop->format == MPV_FORMAT_FLAG) {
        const bool nextBuf = (*static_cast<int*>(prop->data)) != 0;
        if (m_buffering != nextBuf) {
            m_buffering = nextBuf;
            emit bufferingChanged();
        }
    } else if (name == "aid" && prop->format == MPV_FORMAT_INT64) {
        m_currentAid = static_cast<int>(*static_cast<int64_t*>(prop->data));
        updateTrackSelection(true, m_currentAid);
    } else if (name == "sid") {
        m_currentSid = (prop->format == MPV_FORMAT_INT64) ? static_cast<int>(*static_cast<int64_t*>(prop->data)) : 0;
        updateTrackSelection(false, m_currentSid);
    } else if (name == "track-list" && prop->format == MPV_FORMAT_NODE && prop->data) {
        updateTracksFromNode(*static_cast<const mpv_node*>(prop->data));
    } else if (name == "video-params/w" && prop->format == MPV_FORMAT_INT64) {
        m_videoW = *static_cast<int64_t*>(prop->data);
        emitUpdatedVideoInfo();
    } else if (name == "video-params/h" && prop->format == MPV_FORMAT_INT64) {
        m_videoH = *static_cast<int64_t*>(prop->data);
        emitUpdatedVideoInfo();
    } else if (name == "video-codec" && prop->format == MPV_FORMAT_STRING && prop->data) {
        const char* s = *static_cast<const char**>(prop->data);
        m_videoCodec = s ? QString::fromUtf8(s).toUpper() : QString();
        emitUpdatedVideoInfo();
    } else if (name == "hwdec-current" && prop->format == MPV_FORMAT_STRING && prop->data) {
        const char* s = *static_cast<const char**>(prop->data);
        m_hwdecCurrent = (s && qstrcmp(s, "no") != 0) ? QString::fromUtf8(s).toUpper() : QString();
        emitUpdatedVideoInfo();
    }
}

void MpvVideoItem::emitUpdatedVideoInfo() {
    QStringList parts;
    if (m_videoW > 0 && m_videoH > 0) parts << QStringLiteral("%1x%2").arg(m_videoW).arg(m_videoH);
    if (!m_videoCodec.isEmpty()) parts << m_videoCodec;
    if (!m_hwdecCurrent.isEmpty()) parts << m_hwdecCurrent;
    const QString nextInfo = parts.join(QStringLiteral(u" \u2022 "));
    if (m_videoInfo != nextInfo) {
        m_videoInfo = nextInfo;
        emit mediaMetadataChanged();
    }
}

void MpvVideoItem::updateTrackSelection(bool isAudio, int selectedId) {
    QVariantList& target = isAudio ? m_audioTracks : m_subtitleTracks;
    for (int i = 0; i < target.size(); ++i) {
        QVariantMap tr = target[i].toMap();
        tr.insert(QStringLiteral("selected"), tr.value(QStringLiteral("id")).toInt() == selectedId);
        target[i] = tr;
    }
    emit tracksChanged();
}

void MpvVideoItem::updateTracksFromNode(const mpv_node& node) {
    QVariantList audio;
    QVariantList subs;
    int nextAid = m_currentAid;
    int nextSid = m_currentSid;
    if (node.format == MPV_FORMAT_NODE_ARRAY && node.u.list) {
        for (int i = 0; i < node.u.list->num; ++i) {
            const mpv_node& item = node.u.list->values[i];
            if (item.format != MPV_FORMAT_NODE_MAP || !item.u.list) continue;
            QString type, title, lang, codec;
            int id = 0;
            bool selected = false;
            bool external = false;
            for (int k = 0; k < item.u.list->num; ++k) {
                const QByteArray key(item.u.list->keys[k]);
                const mpv_node& v = item.u.list->values[k];
                if (key == "type" && v.format == MPV_FORMAT_STRING) type = QString::fromUtf8(v.u.string);
                else if (key == "id" && v.format == MPV_FORMAT_INT64) id = static_cast<int>(v.u.int64);
                else if (key == "title" && v.format == MPV_FORMAT_STRING) title = QString::fromUtf8(v.u.string);
                else if (key == "lang" && v.format == MPV_FORMAT_STRING) lang = QString::fromUtf8(v.u.string);
                else if (key == "codec" && v.format == MPV_FORMAT_STRING) codec = QString::fromUtf8(v.u.string);
                else if (key == "selected" && v.format == MPV_FORMAT_FLAG) selected = (v.u.flag != 0);
                else if (key == "external" && v.format == MPV_FORMAT_FLAG) external = (v.u.flag != 0);
            }
            QVariantMap tr;
            tr.insert(QStringLiteral("id"), id);
            tr.insert(QStringLiteral("title"), title);
            tr.insert(QStringLiteral("lang"), lang);
            tr.insert(QStringLiteral("codec"), codec.toUpper());
            tr.insert(QStringLiteral("selected"), selected);
            tr.insert(QStringLiteral("external"), external);
            QString label = title;
            if (label.isEmpty() && !lang.isEmpty()) label = lang.toUpper();
            if (label.isEmpty()) label = QStringLiteral("Track %1").arg(id);
            if (!lang.isEmpty() && !label.contains(lang, Qt::CaseInsensitive)) {
                label += QStringLiteral(" (%1)").arg(lang.toUpper());
            }
            if (!codec.isEmpty()) {
                label += QStringLiteral(u" \u2022 ") + codec.toUpper();
            }
            tr.insert(QStringLiteral("label"), label);

            if (type == QStringLiteral("audio")) {
                audio.append(tr);
                if (selected) nextAid = id;
            } else if (type == QStringLiteral("sub")) {
                subs.append(tr);
                if (selected) nextSid = id;
            }
        }
    }
    m_currentAid = nextAid;
    m_currentSid = nextSid;
    m_audioTracks = audio;
    m_subtitleTracks = subs;
    emit tracksChanged();
}
