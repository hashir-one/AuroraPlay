#include "player/MpvAudioPlayer.hpp"

#include <QByteArray>
#include <QMetaObject>
#include <QMutexLocker>
#include <QStringList>
#include <QtGlobal>

#include <array>

namespace {
void onMpvAudioWakeup(void* ctx) {
    auto* holder = static_cast<std::shared_ptr<CallbackGate>*>(ctx);
    if (!holder) return;
    const std::shared_ptr<CallbackGate> gate = *holder;
    if (!gate) return;
    QMutexLocker lk(&gate->mu);
    if (!gate->alive || !gate->target) return;
    QMetaObject::invokeMethod(gate->target, [gate]() {
        MpvAudioPlayer* player = nullptr;
        {
            QMutexLocker lk2(&gate->mu);
            if (!gate->alive || !gate->target) return;
            player = static_cast<MpvAudioPlayer*>(gate->target);
        }
        player->onMpvEvents();
    }, Qt::QueuedConnection);
}
} // namespace

MpvAudioPlayer::MpvAudioPlayer(QObject* parent)
    : QObject(parent),
      m_gate(std::make_shared<CallbackGate>()) {
    m_gate->target = this;
    m_gate->alive = true;
    m_fadeTimer.setInterval(18);
    connect(&m_fadeTimer, &QTimer::timeout, this, [this]() {
        m_fadeGain = qMin(1.0, m_fadeGain + 0.14);
        if (m_mpv) {
            double effectiveVol = qBound(0.0, m_volume * m_fadeGain, 150.0);
            m_api.set_property_async(m_mpv, 0, "volume", MPV_FORMAT_DOUBLE, &effectiveVol);
        }
        if (m_fadeGain >= 0.999) {
            m_fadeGain = 1.0;
            m_fadeTimer.stop();
        }
    });
}

MpvAudioPlayer::~MpvAudioPlayer() {
    if (m_gate) {
        QMutexLocker lk(&m_gate->mu);
        m_gate->alive = false;
        m_gate->target = nullptr;
    }
    if (m_mpv) {
        if (m_api.set_wakeup_callback) {
            m_api.set_wakeup_callback(m_mpv, nullptr, nullptr);
        }
        const char* stopCmd[] = {"stop", nullptr};
        if (m_api.command_async) {
            m_api.command_async(m_mpv, 0, stopCmd);
        }
        if (m_api.terminate_destroy) {
            m_api.terminate_destroy(m_mpv);
        }
        m_mpv = nullptr;
    }
    delete m_wakeupCtx;
    m_wakeupCtx = nullptr;
}

QString MpvAudioPlayer::buildEqualizerFilter(bool enabled, const QList<double>& gainsDb) {
    if (!enabled || gainsDb.isEmpty()) {
        return {};
    }
    static constexpr std::array<int, 10> kBandFreqs = {32, 64, 125, 250, 500, 1000, 2000, 4000, 8000, 16000};
    QStringList stages;
    const int count = qMin(static_cast<int>(kBandFreqs.size()), static_cast<int>(gainsDb.size()));
    for (int i = 0; i < count; ++i) {
        const double g = qBound(-12.0, gainsDb.at(i), 12.0);
        if (qAbs(g) < 0.05) {
            continue;
        }
        stages << QStringLiteral("equalizer=f=%1:width_type=o:width=1.0:g=%2")
                      .arg(kBandFreqs[static_cast<size_t>(i)])
                      .arg(QString::number(g, 'f', 1));
    }
    if (stages.isEmpty()) {
        return {};
    }
    return QStringLiteral("lavfi=[") + stages.join(QLatin1Char(',')) + QLatin1Char(']');
}

QString MpvAudioPlayer::buildAudioFilter(bool enabled, const QList<double>& gainsDb, bool deepBassMode) {
    if (!enabled) {
        return {};
    }
    if (!deepBassMode) {
        return buildEqualizerFilter(enabled, gainsDb);
    }
    static constexpr std::array<int, 10> kBandFreqs = {32, 64, 125, 250, 500, 1000, 2000, 4000, 8000, 16000};
    QStringList stages;
    // Gentle headroom attenuation + warm sub-bass shelf + 10-band curve + soft peak limiter
    stages << QStringLiteral("volume=-2.0dB")
           << QStringLiteral("lowshelf=f=50:width_type=s:width=0.7:g=2.5");
    const int count = qMin(static_cast<int>(kBandFreqs.size()), static_cast<int>(gainsDb.size()));
    for (int i = 0; i < count; ++i) {
        const double g = qBound(-12.0, gainsDb.at(i), 12.0);
        if (qAbs(g) < 0.05) {
            continue;
        }
        stages << QStringLiteral("equalizer=f=%1:width_type=o:width=1.0:g=%2")
                      .arg(kBandFreqs[static_cast<size_t>(i)])
                      .arg(QString::number(g, 'f', 1));
    }
    stages << QStringLiteral("alimiter=limit=0.94:attack=5:release=60");
    return QStringLiteral("lavfi=[") + stages.join(QLatin1Char(',')) + QLatin1Char(']');
}

bool MpvAudioPlayer::ensureEngine() {
    if (m_mpv) {
        return true;
    }
    m_api = loadMpvApi();
    if (!m_api.loaded) {
        m_engineError = m_api.errorString;
        qWarning("[MpvAudio] Init failed: %s", qPrintable(m_engineError));
        emit engineStateChanged();
        return false;
    }

    mpv_handle* raw = m_api.create();
    if (!raw) {
        m_engineError = QStringLiteral("mpv_create() returned null for audio player");
        qWarning("[MpvAudio] %s", qPrintable(m_engineError));
        emit engineStateChanged();
        return false;
    }

    m_api.set_option_string(raw, "vid", "no");
    m_api.set_option_string(raw, "vo", "null");
    const QByteArray aoEnv = qgetenv("AURORA_MPV_AO");
    m_api.set_option_string(raw, "ao", aoEnv.isEmpty() ? "wasapi,null" : aoEnv.constData());
    m_api.set_option_string(raw, "audio-display", "no");
    m_api.set_option_string(raw, "keep-open", "no");
    m_api.set_option_string(raw, "ytdl", "no");
    m_api.set_option_string(raw, "osc", "no");
    m_api.set_option_string(raw, "osd-level", "0");
    m_api.set_option_string(raw, "cache", "yes");
    m_api.set_option_string(raw, "cache-secs", "35");
    m_api.set_option_string(raw, "demuxer-readahead-secs", "20");
    m_api.set_option_string(raw, "gapless-audio", "yes");
    m_api.set_option_string(raw, "demuxer-max-bytes", "16777216");
    m_api.set_option_string(raw, "demuxer-max-back-bytes", "4194304");
    m_api.set_option_string(raw, "network-timeout", "15");
    m_api.set_option_string(raw, "tls-verify", "yes");
    m_api.set_option_string(raw, "audio-pitch-correction", "yes");
    m_api.set_option_string(raw, "volume-max", "150");
    m_api.set_option_string(raw, "user-agent", "AuroraPlayDesktop/" AURORAPLAY_DESKTOP_VERSION);

    if (m_api.initialize(raw) < 0) {
        m_api.terminate_destroy(raw);
        m_engineError = QStringLiteral("mpv_initialize() failed for audio player");
        qWarning("[MpvAudio] %s", qPrintable(m_engineError));
        emit engineStateChanged();
        return false;
    }

    m_mpv = raw;
    if (m_api.request_log_messages) {
        m_api.request_log_messages(m_mpv, "error");
    }
    m_wakeupCtx = new std::shared_ptr<CallbackGate>(m_gate);
    m_api.set_wakeup_callback(m_mpv, onMpvAudioWakeup, m_wakeupCtx);

    m_api.observe_property(m_mpv, 0, "time-pos", MPV_FORMAT_DOUBLE);
    m_api.observe_property(m_mpv, 0, "duration", MPV_FORMAT_DOUBLE);
    m_api.observe_property(m_mpv, 0, "pause", MPV_FORMAT_FLAG);
    m_api.observe_property(m_mpv, 0, "paused-for-cache", MPV_FORMAT_FLAG);

    m_api.set_property_async(m_mpv, 0, "volume", MPV_FORMAT_DOUBLE, &m_volume);
    m_api.set_property_async(m_mpv, 0, "speed", MPV_FORMAT_DOUBLE, &m_speed);
    applyEqualizerProperty();

    m_engineError.clear();
    emit engineStateChanged();
    return true;
}

void MpvAudioPlayer::loadAndPlay(const QString& url, double startPositionSec, bool startPaused) {
    const QString trimmed = url.trimmed();
    if (trimmed.isEmpty()) {
        emit trackEnded(false, QStringLiteral("Empty audio stream URL"));
        return;
    }
    if (!ensureEngine()) {
        emit trackEnded(false, m_engineError.isEmpty() ? QStringLiteral("Audio engine unavailable") : m_engineError);
        return;
    }

    m_pendingStartSeekSec = qMax(0.0, startPositionSec);
    m_position = m_pendingStartSeekSec;
    emit positionChanged();

    m_paused = startPaused;
    emit pausedChanged();
    int pauseFlag = startPaused ? 1 : 0;
    m_api.set_property_async(m_mpv, 0, "pause", MPV_FORMAT_FLAG, &pauseFlag);
    m_fadeGain = startPaused ? 1.0 : 0.28;
    double initialVol = qBound(0.0, m_volume * m_fadeGain, 150.0);
    m_api.set_property_async(m_mpv, 0, "volume", MPV_FORMAT_DOUBLE, &initialVol);
    if (!startPaused) {
        m_fadeTimer.start();
    } else {
        m_fadeTimer.stop();
    }
    m_api.set_property_async(m_mpv, 0, "speed", MPV_FORMAT_DOUBLE, &m_speed);
    applyEqualizerProperty();

    if (!m_buffering && !startPaused) {
        m_buffering = true;
        emit bufferingChanged();
    }

    const QByteArray urlUtf8 = trimmed.toUtf8();
    const char* cmd[] = {"loadfile", urlUtf8.constData(), "replace", nullptr};
    m_api.command_async(m_mpv, 0, cmd);
}

void MpvAudioPlayer::stop() {
    m_pendingStartSeekSec = 0.0;
    if (m_mpv) {
        const char* cmd[] = {"stop", nullptr};
        m_api.command_async(m_mpv, 0, cmd);
    }
    if (!m_paused) {
        m_paused = true;
        emit pausedChanged();
    }
    if (m_buffering) {
        m_buffering = false;
        emit bufferingChanged();
    }
    if (m_position != 0.0) {
        m_position = 0.0;
        emit positionChanged();
    }
    if (m_duration != 0.0) {
        m_duration = 0.0;
        emit durationChanged();
    }
}

void MpvAudioPlayer::setPaused(bool paused) {
    if (m_paused != paused) {
        m_paused = paused;
        emit pausedChanged();
    }
    if (m_mpv) {
        int flag = paused ? 1 : 0;
        m_api.set_property_async(m_mpv, 0, "pause", MPV_FORMAT_FLAG, &flag);
    }
}

void MpvAudioPlayer::seekAbsolute(double sec) {
    const double target = (m_duration > 0.0) ? qBound(0.0, sec, m_duration) : qMax(0.0, sec);
    m_position = target;
    emit positionChanged();
    if (!m_mpv) {
        m_pendingStartSeekSec = target;
        return;
    }
    const QByteArray val = QByteArray::number(target, 'f', 3);
    const char* cmd[] = {"seek", val.constData(), "absolute+exact", nullptr};
    m_api.command_async(m_mpv, 0, cmd);
}

void MpvAudioPlayer::setVolume(double vol) {
    const double clamped = qBound(0.0, vol, 150.0);
    if (!qFuzzyCompare(m_volume, clamped)) {
        m_volume = clamped;
        emit volumeChanged();
    }
    if (m_mpv) {
        double effectiveVol = qBound(0.0, m_volume * m_fadeGain, 150.0);
        m_api.set_property_async(m_mpv, 0, "volume", MPV_FORMAT_DOUBLE, &effectiveVol);
    }
}

void MpvAudioPlayer::setSpeed(double rate) {
    const double clamped = qBound(0.5, rate, 2.0);
    if (!qFuzzyCompare(m_speed, clamped)) {
        m_speed = clamped;
        emit speedChanged();
    }
    if (m_mpv) {
        m_api.set_property_async(m_mpv, 0, "speed", MPV_FORMAT_DOUBLE, &m_speed);
    }
}

void MpvAudioPlayer::setEqualizer(bool enabled, const QList<double>& gainsDb, bool deepBassMode) {
    m_eqEnabled = enabled;
    m_deepBassMode = deepBassMode;
    m_eqGains = gainsDb;
    while (m_eqGains.size() < 10) {
        m_eqGains.append(0.0);
    }
    applyEqualizerProperty();
}

void MpvAudioPlayer::applyEqualizerProperty() {
    if (!m_mpv) return;
    const QByteArray filterUtf8 = buildAudioFilter(m_eqEnabled, m_eqGains, m_deepBassMode).toUtf8();
    const char* afOpt = filterUtf8.constData();
    m_api.set_property_async(m_mpv, 0, "af", MPV_FORMAT_STRING, &afOpt);
}

void MpvAudioPlayer::onMpvEvents() {
    if (!m_mpv) return;
    {
        QMutexLocker lk(&m_gate->mu);
        if (!m_gate->alive) return;
    }
    while (m_mpv) {
        mpv_event* ev = m_api.wait_event(m_mpv, 0.0);
        if (!ev || ev->event_id == MPV_EVENT_NONE) {
            break;
        }
        switch (ev->event_id) {
        case MPV_EVENT_PROPERTY_CHANGE:
            handlePropertyChange(static_cast<mpv_event_property*>(ev->data));
            break;
        case MPV_EVENT_FILE_LOADED: {
            if (m_buffering) {
                m_buffering = false;
                emit bufferingChanged();
            }
            if (m_pendingStartSeekSec > 0.5) {
                const double target = m_pendingStartSeekSec;
                m_pendingStartSeekSec = 0.0;
                seekAbsolute(target);
            }
            emit trackLoaded();
            break;
        }
        case MPV_EVENT_PLAYBACK_RESTART:
            if (m_buffering) {
                m_buffering = false;
                emit bufferingChanged();
            }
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
                err = m_api.error_string ? QString::fromUtf8(m_api.error_string(ef->error)) : QStringLiteral("Audio playback error");
                qWarning("[MpvAudio] Playback error: %s", qPrintable(err));
            }
            emit trackEnded(eof, err);
            break;
        }
        case MPV_EVENT_LOG_MESSAGE: {
            auto* lm = static_cast<mpv_event_log_message*>(ev->data);
            if (lm && lm->text) {
                qWarning("[MpvAudio:%s] %s", lm->prefix ? lm->prefix : "core", QString::fromUtf8(lm->text).trimmed().toUtf8().constData());
            }
            break;
        }
        default:
            break;
        }
    }
}

void MpvAudioPlayer::handlePropertyChange(mpv_event_property* prop) {
    if (!prop || !prop->name || !prop->data) return;
    const QByteArray name(prop->name);
    if (name == "time-pos" && prop->format == MPV_FORMAT_DOUBLE) {
        const double nextPos = *static_cast<double*>(prop->data);
        if (qAbs(nextPos - m_position) >= 0.25 || nextPos < m_position) {
            m_position = nextPos;
            emit positionChanged();
        }
    } else if (name == "duration" && prop->format == MPV_FORMAT_DOUBLE) {
        const double nextDur = *static_cast<double*>(prop->data);
        if (qAbs(nextDur - m_duration) >= 0.05) {
            m_duration = nextDur;
            emit durationChanged();
        }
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
    }
}
