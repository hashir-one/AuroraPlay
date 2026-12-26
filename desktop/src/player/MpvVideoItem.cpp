#include "player/MpvVideoItem.hpp"
#include "player/PlayerMath.hpp"

#include <QHash>
#include <QMetaObject>
#include <QMutexLocker>
#include <QOpenGLContext>
#include <QOpenGLBuffer>
#include <QOpenGLFramebufferObject>
#include <QOpenGLFramebufferObjectFormat>
#include <QOpenGLFunctions>
#include <QOpenGLShaderProgram>
#include <QOpenGLVertexArrayObject>
#include <QPointer>
#include <QQuickOpenGLUtils>
#include <QQuickWindow>
#include <QUrl>

#ifdef Q_OS_WIN
#include <windows.h>
#endif

namespace {
bool trackLangMatchesPref(const QString& trackLang, const QString& prefRaw) {
    const QString t = trackLang.trimmed().toLower();
    const QString p = prefRaw.trimmed().toLower();
    if (t.isEmpty() || p.isEmpty() || p == QStringLiteral("off")) return false;
    if (t == p || t.startsWith(p) || p.startsWith(t)) return true;
    static const QHash<QString, QStringList> kIsoAliases = {
        {QStringLiteral("en"), {QStringLiteral("eng")}},
        {QStringLiteral("eng"), {QStringLiteral("en")}},
        {QStringLiteral("ja"), {QStringLiteral("jpn")}},
        {QStringLiteral("jpn"), {QStringLiteral("ja")}},
        {QStringLiteral("hi"), {QStringLiteral("hin")}},
        {QStringLiteral("hin"), {QStringLiteral("hi")}},
        {QStringLiteral("es"), {QStringLiteral("spa")}},
        {QStringLiteral("spa"), {QStringLiteral("es")}},
        {QStringLiteral("fr"), {QStringLiteral("fre"), QStringLiteral("fra")}},
        {QStringLiteral("de"), {QStringLiteral("ger"), QStringLiteral("deu")}},
        {QStringLiteral("ko"), {QStringLiteral("kor")}},
        {QStringLiteral("zh"), {QStringLiteral("chi"), QStringLiteral("zho")}},
    };
    const QStringList aliases = kIsoAliases.value(p);
    for (const QString& a : aliases) {
        if (t == a || t.startsWith(a)) return true;
    }
    return false;
}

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

void onMpvWakeupCallback(void* ctx) {
    auto* holder = static_cast<std::shared_ptr<CallbackGate>*>(ctx);
    if (!holder) return;
    const std::shared_ptr<CallbackGate> gate = *holder;
    if (!gate) return;
    QMutexLocker lk(&gate->mu);
    if (!gate->alive || !gate->target) return;
    QMetaObject::invokeMethod(gate->target, [gate]() {
        MpvVideoItem* item = nullptr;
        {
            QMutexLocker lk2(&gate->mu);
            if (!gate->alive || !gate->target) return;
            item = static_cast<MpvVideoItem*>(gate->target);
        }
        item->onMpvEvents();
    }, Qt::QueuedConnection);
}

void onMpvRenderUpdateCallback(void* ctx) {
    auto* holder = static_cast<std::shared_ptr<CallbackGate>*>(ctx);
    if (!holder) return;
    const std::shared_ptr<CallbackGate> gate = *holder;
    if (!gate) return;
    QMutexLocker lk(&gate->mu);
    if (!gate->alive || !gate->target) return;
    QMetaObject::invokeMethod(gate->target, [gate]() {
        MpvVideoItem* item = nullptr;
        {
            QMutexLocker lk2(&gate->mu);
            if (!gate->alive || !gate->target) return;
            item = static_cast<MpvVideoItem*>(gate->target);
        }
        item->update();
    }, Qt::QueuedConnection);
}
} // namespace

class MpvRenderer : public QQuickFramebufferObject::Renderer {
public:
    explicit MpvRenderer(const MpvVideoItem* item)
        : m_item(const_cast<MpvVideoItem*>(item)),
          m_api(loadMpvApi()),
          m_session(item ? item->m_session : nullptr),
          m_gate(item ? item->m_gate : nullptr),
          m_renderActive(item ? item->m_renderActive : nullptr) {}

    ~MpvRenderer() override {
        if (m_sgConn) {
            QObject::disconnect(m_sgConn);
        }
        cleanupGL();
    }

    void cleanupGL() {
        if (QOpenGLContext::currentContext() != nullptr) {
            m_cornerVao.destroy();
            m_cornerVbo.destroy();
            m_cornerProgram.reset();
        }
        if (m_renderCtx && m_api.render_context_free) {
            if (m_api.render_context_set_update_callback) {
                m_api.render_context_set_update_callback(m_renderCtx, nullptr, nullptr);
            }
            m_api.render_context_free(m_renderCtx);
            m_renderCtx = nullptr;
        }
        m_renderGateHolder.reset();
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
                m_renderGateHolder = m_gate;
                m_api.render_context_set_update_callback(m_renderCtx, onMpvRenderUpdateCallback, &m_renderGateHolder);
                if (m_gate) {
                    QMutexLocker lk(&m_gate->mu);
                    if (m_gate->alive && m_gate->target) {
                        auto gate = m_gate;
                        QMetaObject::invokeMethod(m_gate->target, [gate]() {
                            MpvVideoItem* itemPtr = nullptr;
                            {
                                QMutexLocker lk2(&gate->mu);
                                if (!gate->alive || !gate->target) return;
                                itemPtr = static_cast<MpvVideoItem*>(gate->target);
                            }
                            itemPtr->onRendererReady();
                        }, Qt::QueuedConnection);
                    }
                }
            }
        }
        QOpenGLFramebufferObjectFormat fmt;
        return new QOpenGLFramebufferObject(size, fmt);
    }

    void synchronize(QQuickFramebufferObject* item) override {
        QQuickWindow* nextWin = item ? item->window() : nullptr;
        if (nextWin != m_window) {
            if (m_sgConn) {
                QObject::disconnect(m_sgConn);
            }
            m_window = nextWin;
            if (m_window) {
                m_sgConn = QObject::connect(m_window, &QQuickWindow::sceneGraphInvalidated, m_window, [this]() {
                    cleanupGL();
                }, Qt::DirectConnection);
            }
        }
        if (auto* v = qobject_cast<MpvVideoItem*>(item)) {
            m_item = v;
            const qreal dpr = m_window ? m_window->effectiveDevicePixelRatio() : 1.0;
            m_cornerRadiusPx = static_cast<float>(qMax(0.0, v->cornerRadius()) * dpr);
        }
    }

    void render() override {
        QOpenGLFramebufferObject* fbo = framebufferObject();
        if (!fbo) return;
        if (m_renderCtx && m_api.render_context_update) {
            m_api.render_context_update(m_renderCtx);
        }
        if (!m_renderCtx || !m_api.render_context_render || !m_renderActive || !m_renderActive->load()) {
            if (QOpenGLContext* ctx = QOpenGLContext::currentContext()) {
                if (QOpenGLFunctions* fn = ctx->functions()) {
                    fn->glViewport(0, 0, fbo->width(), fbo->height());
                    fn->glClearColor(0.016f, 0.020f, 0.031f, 1.0f);
                    fn->glClear(GL_COLOR_BUFFER_BIT);
                }
            }
            applyRoundedCornersGL(fbo->width(), fbo->height(), m_cornerRadiusPx);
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
        int blockTargetTime = 0;
        mpv_render_param params[] = {
            {MPV_RENDER_PARAM_OPENGL_FBO, &mpvFbo},
            {MPV_RENDER_PARAM_FLIP_Y, &flipY},
            {MPV_RENDER_PARAM_BLOCK_FOR_TARGET_TIME, &blockTargetTime},
            {MPV_RENDER_PARAM_INVALID, nullptr},
        };
        m_api.render_context_render(m_renderCtx, params);
        QQuickOpenGLUtils::resetOpenGLState();
        fbo->bind();
        applyRoundedCornersGL(fbo->width(), fbo->height(), m_cornerRadiusPx);
        QQuickOpenGLUtils::resetOpenGLState();
    }

private:
    void applyRoundedCornersGL(int w, int h, float radiusPx) {
        if (radiusPx <= 0.5f || w <= 2 || h <= 2) return;
        QOpenGLContext* ctx = QOpenGLContext::currentContext();
        if (!ctx) return;
        QOpenGLFunctions* fn = ctx->functions();
        if (!fn) return;

        if (!m_cornerProgram) {
            auto prog = std::make_unique<QOpenGLShaderProgram>();
            const bool core = (ctx->format().profile() == QSurfaceFormat::CoreProfile);
            const char* vsrc = core
                ? "#version 150\nin vec2 aPos;\nin vec2 aUv;\nout vec2 vUv;\nvoid main(){ gl_Position = vec4(aPos, 0.0, 1.0); vUv = aUv; }\n"
                : "attribute vec2 aPos;\nattribute vec2 aUv;\nvarying vec2 vUv;\nvoid main(){ gl_Position = vec4(aPos, 0.0, 1.0); vUv = aUv; }\n";
            const char* fsrc = core
                ? "#version 150\nin vec2 vUv;\nuniform float uRadius;\nout vec4 fragOut;\nvoid main(){ float d = length(vUv) * uRadius; float cov = 1.0 - smoothstep(uRadius - 0.85, uRadius + 0.85, d); fragOut = vec4(cov, cov, cov, cov); }\n"
                : "varying vec2 vUv;\nuniform float uRadius;\nvoid main(){ float d = length(vUv) * uRadius; float cov = 1.0 - smoothstep(uRadius - 0.85, uRadius + 0.85, d); gl_FragColor = vec4(cov, cov, cov, cov); }\n";
            if (!prog->addShaderFromSourceCode(QOpenGLShader::Vertex, vsrc) ||
                !prog->addShaderFromSourceCode(QOpenGLShader::Fragment, fsrc)) {
                return;
            }
            prog->bindAttributeLocation("aPos", 0);
            prog->bindAttributeLocation("aUv", 1);
            if (!prog->link()) return;
            m_cornerProgram = std::move(prog);
        }

        const float rx = qMin(radiusPx, static_cast<float>(w) * 0.5f);
        const float ry = qMin(radiusPx, static_cast<float>(h) * 0.5f);
        const float dx = (2.0f * rx) / static_cast<float>(w);
        const float dy = (2.0f * ry) / static_cast<float>(h);

        // 4 small corner quads in NDC where uv=(0,0) sits at arc center and uv=(1,1) sits at outer corner tip
        const float verts[] = {
            // Top-left (-1.. -1+dx, 1-dy .. 1)
            -1.0f,       1.0f,        1.0f, 1.0f,
            -1.0f + dx,  1.0f,        0.0f, 1.0f,
            -1.0f + dx,  1.0f - dy,   0.0f, 0.0f,
            -1.0f,       1.0f,        1.0f, 1.0f,
            -1.0f + dx,  1.0f - dy,   0.0f, 0.0f,
            -1.0f,       1.0f - dy,   1.0f, 0.0f,
            // Top-right (1-dx..1, 1-dy..1)
             1.0f - dx,  1.0f,        0.0f, 1.0f,
             1.0f,       1.0f,        1.0f, 1.0f,
             1.0f,       1.0f - dy,   1.0f, 0.0f,
             1.0f - dx,  1.0f,        0.0f, 1.0f,
             1.0f,       1.0f - dy,   1.0f, 0.0f,
             1.0f - dx,  1.0f - dy,   0.0f, 0.0f,
            // Bottom-left (-1..-1+dx, -1..-1+dy)
            -1.0f,      -1.0f + dy,   1.0f, 0.0f,
            -1.0f + dx, -1.0f + dy,   0.0f, 0.0f,
            -1.0f + dx, -1.0f,        0.0f, 1.0f,
            -1.0f,      -1.0f + dy,   1.0f, 0.0f,
            -1.0f + dx, -1.0f,        0.0f, 1.0f,
            -1.0f,      -1.0f,        1.0f, 1.0f,
            // Bottom-right (1-dx..1, -1..-1+dy)
             1.0f - dx, -1.0f + dy,   0.0f, 0.0f,
             1.0f,      -1.0f + dy,   1.0f, 0.0f,
             1.0f,      -1.0f,        1.0f, 1.0f,
             1.0f - dx, -1.0f + dy,   0.0f, 0.0f,
             1.0f,      -1.0f,        1.0f, 1.0f,
             1.0f - dx, -1.0f,        0.0f, 1.0f,
        };

        fn->glViewport(0, 0, w, h);
        fn->glDisable(GL_DEPTH_TEST);
        fn->glDisable(GL_SCISSOR_TEST);
        fn->glEnable(GL_BLEND);
        fn->glBlendFunc(GL_ZERO, GL_SRC_COLOR);

        if (!m_cornerVao.isCreated()) m_cornerVao.create();
        QOpenGLVertexArrayObject::Binder vaoBind(&m_cornerVao);
        if (!m_cornerVbo.isCreated()) {
            m_cornerVbo.create();
            m_cornerVbo.setUsagePattern(QOpenGLBuffer::DynamicDraw);
        }
        m_cornerVbo.bind();
        m_cornerVbo.allocate(verts, sizeof(verts));

        m_cornerProgram->bind();
        m_cornerProgram->setUniformValue("uRadius", radiusPx);
        fn->glEnableVertexAttribArray(0);
        fn->glEnableVertexAttribArray(1);
        fn->glVertexAttribPointer(0, 2, GL_FLOAT, GL_FALSE, 4 * sizeof(float), nullptr);
        fn->glVertexAttribPointer(1, 2, GL_FLOAT, GL_FALSE, 4 * sizeof(float), reinterpret_cast<const void*>(2 * sizeof(float)));
        fn->glDrawArrays(GL_TRIANGLES, 0, 24);
        fn->glDisableVertexAttribArray(0);
        fn->glDisableVertexAttribArray(1);
        m_cornerVbo.release();
        m_cornerProgram->release();
        fn->glDisable(GL_BLEND);
    }

    QPointer<MpvVideoItem> m_item;
    QQuickWindow* m_window = nullptr;
    QMetaObject::Connection m_sgConn;
    float m_cornerRadiusPx = 0.0f;
    QOpenGLVertexArrayObject m_cornerVao;
    QOpenGLBuffer m_cornerVbo{QOpenGLBuffer::VertexBuffer};
    std::unique_ptr<QOpenGLShaderProgram> m_cornerProgram;
    MpvApiTable m_api;
    std::shared_ptr<MpvHandleOwner> m_session;
    std::shared_ptr<CallbackGate> m_gate;
    std::shared_ptr<CallbackGate> m_renderGateHolder;
    std::shared_ptr<std::atomic<bool>> m_renderActive;
    mpv_render_context* m_renderCtx = nullptr;
};

MpvVideoItem::MpvVideoItem(QQuickItem* parent)
    : QQuickFramebufferObject(parent),
      m_api(loadMpvApi()),
      m_gate(std::make_shared<CallbackGate>()),
      m_renderActive(std::make_shared<std::atomic<bool>>(false)) {
    m_gate->target = this;
    m_gate->alive = true;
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
    m_api.set_option_string(rawMpv, "profile", "fast");
    m_api.set_option_string(rawMpv, "hwdec", "auto-safe");
    m_api.set_option_string(rawMpv, "vd-lavc-dr", "no");
    m_api.set_option_string(rawMpv, "vd-lavc-threads", "0");
    m_api.set_option_string(rawMpv, "opengl-pbo", "yes");
    m_api.set_option_string(rawMpv, "fbo-format", "rgba8");
    m_api.set_option_string(rawMpv, "scale", "bilinear");
    m_api.set_option_string(rawMpv, "cscale", "bilinear");
    m_api.set_option_string(rawMpv, "dscale", "bilinear");
    m_api.set_option_string(rawMpv, "hdr-compute-peak", "no");
    m_api.set_option_string(rawMpv, "tone-mapping", "hable");
    m_api.set_option_string(rawMpv, "dither", "no");
    m_api.set_option_string(rawMpv, "deband", "no");
    m_api.set_option_string(rawMpv, "video-timing-offset", "0");
    m_api.set_option_string(rawMpv, "framedrop", "vo");
    m_api.set_option_string(rawMpv, "keep-open", "no");
    m_api.set_option_string(rawMpv, "ytdl", "no");
    m_api.set_option_string(rawMpv, "cache", "yes");
    m_api.set_option_string(rawMpv, "cache-secs", "20");
    m_api.set_option_string(rawMpv, "demuxer-max-bytes", "67108864");
    m_api.set_option_string(rawMpv, "demuxer-max-back-bytes", "16777216");
    m_api.set_option_string(rawMpv, "demuxer-readahead-secs", "15");
    m_api.set_option_string(rawMpv, "cache-pause-wait", "2");
    m_api.set_option_string(rawMpv, "hr-seek", "yes");
    m_api.set_option_string(rawMpv, "hr-seek-framedrop", "yes");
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
    m_session->wakeupHolder = std::make_unique<std::shared_ptr<CallbackGate>>(m_gate);
    m_mpv = rawMpv;

    if (m_api.request_log_messages) {
        m_api.request_log_messages(m_mpv, "error");
    }

    m_api.set_wakeup_callback(m_mpv, onMpvWakeupCallback, m_session->wakeupHolder.get());
    m_api.observe_property(m_mpv, 0, "time-pos", MPV_FORMAT_DOUBLE);
    m_api.observe_property(m_mpv, 0, "duration", MPV_FORMAT_DOUBLE);
    m_api.observe_property(m_mpv, 0, "pause", MPV_FORMAT_FLAG);
    m_api.observe_property(m_mpv, 0, "paused-for-cache", MPV_FORMAT_FLAG);
    m_api.observe_property(m_mpv, 0, "eof-reached", MPV_FORMAT_FLAG);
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
    if (m_gate) {
        QMutexLocker lk(&m_gate->mu);
        m_gate->alive = false;
        m_gate->target = nullptr;
    }
    if (m_renderActive) m_renderActive->store(false);
    m_progressTimer.stop();
    if (m_mpv) {
        if (m_duration > 1.0 && m_position > 1.0) {
            emit progressReportDue(static_cast<qint64>(m_position * 1000.0),
                                   static_cast<qint64>(m_duration * 1000.0));
        }
        m_api.set_wakeup_callback(m_mpv, nullptr, nullptr);
        const char* stopCmd[] = {"stop", nullptr};
        m_api.command_async(m_mpv, 0, stopCmd);
        m_mpv = nullptr;
    }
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
                             const QString& userAgent, const QString& referrer, bool isLive, bool startPaused) {
    if (!m_mpv || url.trimmed().isEmpty()) return;

    if (m_renderActive) m_renderActive->store(false);
    m_seekPendingTarget = -1.0;
    m_seekChainClock.invalidate();
    m_pendingResumeSec = isLive ? 0.0 : (resumeSec > 1.0 ? resumeSec : 0.0);
    m_pendingSubtitles = isLive ? QVariantList{} : sidecarSubtitles;
    m_eofEmitted = false;
    m_audioPrefApplied = false;
    m_subPrefApplied = false;
    const bool wasPaused = m_paused;
    m_paused = startPaused;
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
    if (wasPaused != m_paused) emit pausedChanged();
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

    const char* tlsOpt = isLive ? "no" : "yes";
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

    double brVal = PlayerMath::mapBrightnessToMpv(m_brightness);
    m_api.set_property_async(m_mpv, 0, "brightness", MPV_FORMAT_DOUBLE, &brVal);

    int64_t fwdBytes = isLive ? 16777216 : 67108864;
    int64_t backBytes = isLive ? 4194304 : 16777216;
    m_api.set_property_async(m_mpv, 0, "demuxer-max-bytes", MPV_FORMAT_INT64, &fwdBytes);
    m_api.set_property_async(m_mpv, 0, "demuxer-max-back-bytes", MPV_FORMAT_INT64, &backBytes);

    const QByteArray urlUtf8 = url.trimmed().toUtf8();
    const char* cmd[] = {"loadfile", urlUtf8.constData(), "replace", nullptr};
    m_api.command_async(m_mpv, 0, cmd);
}

void MpvVideoItem::stopMedia() {
    if (m_renderActive) m_renderActive->store(false);
    m_seekPendingTarget = -1.0;
    m_seekChainClock.invalidate();
    m_pendingResumeSec = 0.0;
    m_eofEmitted = false;
    m_audioPrefApplied = false;
    m_subPrefApplied = false;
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
    double target = (m_duration > 0.0) ? qBound(0.0, sec, m_duration) : qMax(0.0, sec);
    m_seekPendingTarget = target;
    m_seekChainClock.restart();
    m_position = target;
    emit positionChanged();
    m_api.set_property_async(m_mpv, 0, "time-pos", MPV_FORMAT_DOUBLE, &target);
}

void MpvVideoItem::seekRelative(double deltaSec) {
    if (!m_mpv) return;
    if (m_duration > 1.0) {
        const qint64 elapsed = m_seekChainClock.isValid() ? m_seekChainClock.elapsed() : -1;
        const double target = PlayerMath::computeCumulativeSeekTarget(m_position, m_seekPendingTarget, elapsed, deltaSec, m_duration, 850);
        m_seekPendingTarget = target;
        m_seekChainClock.restart();
        m_position = target;
        emit positionChanged();
        const QByteArray targetStr = QByteArray::number(target, 'f', 3);
        const char* cmd[] = {"seek", targetStr.constData(), "absolute+exact", nullptr};
        m_api.command_async(m_mpv, 0, cmd);
        return;
    }
    const QByteArray val = QByteArray::number(deltaSec, 'f', 2);
    const char* cmd[] = {"seek", val.constData(), "relative+exact", nullptr};
    m_api.command_async(m_mpv, 0, cmd);
}

void MpvVideoItem::setVolume(double vol) {
    m_volume = qBound(0.0, vol, 150.0);
    if (m_mpv) {
        m_api.set_property_async(m_mpv, 0, "volume", MPV_FORMAT_DOUBLE, &m_volume);
    }
    emit volumeChanged();
}

void MpvVideoItem::setBrightness(double percent) {
    const double clamped = PlayerMath::clampBrightnessPercent(percent);
    if (qAbs(m_brightness - clamped) < 0.01) return;
    m_brightness = clamped;
    if (m_mpv) {
        double mpvVal = PlayerMath::mapBrightnessToMpv(m_brightness);
        m_api.set_property_async(m_mpv, 0, "brightness", MPV_FORMAT_DOUBLE, &mpvVal);
    }
    emit brightnessChanged();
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

void MpvVideoItem::setCornerRadius(double radius) {
    const double clamped = qMax(0.0, radius);
    if (qAbs(m_cornerRadius - clamped) < 0.01) return;
    m_cornerRadius = clamped;
    emit cornerRadiusChanged();
    update();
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

void MpvVideoItem::setAudioDelay(double sec) {
    const double clamped = qBound(-5.0, qRound(sec * 20.0) / 20.0, 5.0);
    if (!qFuzzyCompare(m_audioDelay, clamped)) {
        m_audioDelay = clamped;
        emit delayChanged();
    }
    if (m_mpv) {
        double v = m_audioDelay;
        m_api.set_property_async(m_mpv, 0, "audio-delay", MPV_FORMAT_DOUBLE, &v);
    }
}

void MpvVideoItem::setSubDelay(double sec) {
    const double clamped = qBound(-10.0, qRound(sec * 10.0) / 10.0, 10.0);
    if (!qFuzzyCompare(m_subDelay, clamped)) {
        m_subDelay = clamped;
        emit delayChanged();
    }
    if (m_mpv) {
        double v = m_subDelay;
        m_api.set_property_async(m_mpv, 0, "sub-delay", MPV_FORMAT_DOUBLE, &v);
    }
}

void MpvVideoItem::setPreferredAudioLang(const QString& lang) {
    const QString norm = lang.trimmed().toLower();
    if (m_preferredAudioLang != norm) {
        m_preferredAudioLang = norm;
        emit trackPrefsChanged();
    }
}

void MpvVideoItem::setPreferredSubtitleLang(const QString& lang) {
    const QString norm = lang.trimmed().toLower();
    if (m_preferredSubtitleLang != norm) {
        m_preferredSubtitleLang = norm;
        emit trackPrefsChanged();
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
    if (m_gate) {
        QMutexLocker lk(&m_gate->mu);
        if (!m_gate->alive) return;
    }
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
                emit playbackFinished(false, err);
            } else if (eof && !m_eofEmitted) {
                m_eofEmitted = true;
                emit playbackFinished(true, QString());
            } else if (!eof) {
                emit playbackFinished(false, err);
            }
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
    if (m_gate) {
        QMutexLocker lk(&m_gate->mu);
        if (m_gate->alive && m_gate->target) {
            auto gate = m_gate;
            QMetaObject::invokeMethod(m_gate->target, [gate]() {
                MpvVideoItem* item = nullptr;
                {
                    QMutexLocker lk2(&gate->mu);
                    if (!gate->alive || !gate->target) return;
                    item = static_cast<MpvVideoItem*>(gate->target);
                }
                item->onMpvEvents();
            }, Qt::QueuedConnection);
        }
    }
}

void MpvVideoItem::handlePropertyChange(mpv_event_property* prop) {
    if (!prop || !prop->name) return;
    const QByteArray name(prop->name);
    if (name == "time-pos" && prop->format == MPV_FORMAT_DOUBLE) {
        const double nextPos = *static_cast<double*>(prop->data);
        // Ignore stale pre-seek time-pos frames for up to 260ms until mpv finishes seeking near target
        if (m_seekChainClock.isValid() && m_seekChainClock.elapsed() < 260 &&
            m_seekPendingTarget >= 0.0 && qAbs(nextPos - m_seekPendingTarget) > 1.5) {
            return;
        }
        if (qAbs(nextPos - m_position) >= 0.25 || nextPos < m_position) {
            m_position = nextPos;
            emit positionChanged();
        }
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
    } else if (name == "eof-reached" && prop->format == MPV_FORMAT_FLAG) {
        const bool reached = (*static_cast<int*>(prop->data)) != 0;
        if (reached && !m_eofEmitted) {
            m_eofEmitted = true;
            if (m_buffering) {
                m_buffering = false;
                emit bufferingChanged();
            }
            emit playbackFinished(true, QString());
        } else if (!reached) {
            // Seeking back clears eof-reached so completion can still fire later
            m_eofEmitted = false;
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
        qInfo("[MPV] video=%lldx%lld codec=%s hwdec=%s",
              static_cast<long long>(m_videoW), static_cast<long long>(m_videoH),
              qPrintable(m_videoCodec), m_hwdecCurrent.isEmpty() ? "SW" : qPrintable(m_hwdecCurrent));
        emitUpdatedVideoInfo();
    }
}

void MpvVideoItem::emitUpdatedVideoInfo() {
    QStringList parts;
    if (m_videoW > 0 && m_videoH > 0) parts << QStringLiteral("%1x%2").arg(m_videoW).arg(m_videoH);
    if (!m_videoCodec.isEmpty()) {
        QString c = m_videoCodec;
        if (c.contains(QStringLiteral("HEVC")) || c.contains(QStringLiteral("H.265"))) c = QStringLiteral("HEVC");
        else if (c.contains(QStringLiteral("AVC")) || c.contains(QStringLiteral("H.264"))) c = QStringLiteral("H.264");
        else if (c.contains(QStringLiteral("AV1"))) c = QStringLiteral("AV1");
        else if (c.contains(QStringLiteral("VP9"))) c = QStringLiteral("VP9");
        parts << c;
    }
    parts << (m_hwdecCurrent.isEmpty() ? QStringLiteral("SW") : m_hwdecCurrent);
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

    // Auto-apply saved audio & subtitle language preference once per loaded item
    if (!m_audioPrefApplied && !m_preferredAudioLang.isEmpty() && !m_audioTracks.isEmpty()) {
        for (const QVariant& av : m_audioTracks) {
            const QVariantMap am = av.toMap();
            if (trackLangMatchesPref(am.value(QStringLiteral("lang")).toString(), m_preferredAudioLang)) {
                m_audioPrefApplied = true;
                const int targetAid = am.value(QStringLiteral("id")).toInt();
                if (targetAid > 0 && targetAid != m_currentAid) setAudioTrack(targetAid);
                break;
            }
        }
        m_audioPrefApplied = true;
    }
    if (!m_subPrefApplied && !m_preferredSubtitleLang.isEmpty() && (!m_subtitleTracks.isEmpty() || m_preferredSubtitleLang == QStringLiteral("off"))) {
        if (m_preferredSubtitleLang == QStringLiteral("off")) {
            m_subPrefApplied = true;
            if (m_currentSid > 0) setSubtitleTrack(0);
        } else {
            for (const QVariant& sv : m_subtitleTracks) {
                const QVariantMap sm = sv.toMap();
                if (trackLangMatchesPref(sm.value(QStringLiteral("lang")).toString(), m_preferredSubtitleLang)) {
                    m_subPrefApplied = true;
                    const int targetSid = sm.value(QStringLiteral("id")).toInt();
                    if (targetSid > 0 && targetSid != m_currentSid) setSubtitleTrack(targetSid);
                    break;
                }
            }
            if (!m_subtitleTracks.isEmpty()) m_subPrefApplied = true;
        }
    }
}
