#pragma once

#include <QList>
#include <QObject>
#include <QString>
#include <QTimer>
#include <atomic>
#include <memory>

#include "player/MpvLibrary.hpp"

struct MpvAudioCallbackCtx;

class MpvAudioPlayer : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool engineReady READ engineReady NOTIFY engineStateChanged)
    Q_PROPERTY(bool paused READ paused NOTIFY pausedChanged)
    Q_PROPERTY(bool buffering READ buffering NOTIFY bufferingChanged)
    Q_PROPERTY(double position READ position NOTIFY positionChanged)
    Q_PROPERTY(double duration READ duration NOTIFY durationChanged)
    Q_PROPERTY(double volume READ volume NOTIFY volumeChanged)
    Q_PROPERTY(double speed READ speed NOTIFY speedChanged)
    Q_PROPERTY(QString engineError READ engineError NOTIFY engineStateChanged)

public:
    explicit MpvAudioPlayer(QObject* parent = nullptr);
    ~MpvAudioPlayer() override;

    bool engineReady() const { return m_mpv != nullptr; }
    bool paused() const { return m_paused; }
    bool buffering() const { return m_buffering; }
    double position() const { return m_position; }
    double duration() const { return m_duration; }
    double volume() const { return m_volume; }
    double speed() const { return m_speed; }
    QString engineError() const { return m_engineError; }

    Q_INVOKABLE bool ensureEngine();
    Q_INVOKABLE void loadAndPlay(const QString& url, double startPositionSec = 0.0, bool startPaused = false);
    Q_INVOKABLE void stop();
    Q_INVOKABLE void setPaused(bool paused);
    Q_INVOKABLE void seekAbsolute(double sec);
    Q_INVOKABLE void setVolume(double vol);
    Q_INVOKABLE void setSpeed(double rate);
    Q_INVOKABLE void setEqualizer(bool enabled, const QList<double>& gainsDb, bool deepBassMode = false);

    // Builds an FFmpeg/mpv lavfi 10-band equalizer string or empty string when bypassed.
    static QString buildEqualizerFilter(bool enabled, const QList<double>& gainsDb);
    // Builds an extended lavfi filter chain with optional Aurora Deep Bass sub-bass shaping and peak limiter.
    static QString buildAudioFilter(bool enabled, const QList<double>& gainsDb, bool deepBassMode);

signals:
    void engineStateChanged();
    void pausedChanged();
    void bufferingChanged();
    void positionChanged();
    void durationChanged();
    void volumeChanged();
    void speedChanged();
    void trackLoaded();
    void trackEnded(bool reachedEof, const QString& error);

public slots:
    void onMpvEvents();

private:
    void handlePropertyChange(mpv_event_property* prop);
    void applyEqualizerProperty();

    MpvApiTable m_api;
    mpv_handle* m_mpv = nullptr;
    MpvAudioCallbackCtx* m_wakeupCtx = nullptr;
    std::shared_ptr<std::atomic<bool>> m_alive;

    bool m_paused = true;
    bool m_buffering = false;
    double m_position = 0.0;
    double m_duration = 0.0;
    double m_volume = 100.0;
    double m_fadeGain = 1.0;
    double m_speed = 1.0;
    double m_pendingStartSeekSec = 0.0;
    bool m_eqEnabled = false;
    bool m_deepBassMode = false;
    QList<double> m_eqGains = QList<double>(10, 0.0);
    QString m_engineError;
    QTimer m_fadeTimer;
};
