#pragma once

#include <QElapsedTimer>
#include <QMutex>
#include <QQuickFramebufferObject>
#include <QTimer>
#include <QVariantList>
#include <atomic>
#include <memory>

#include "player/MpvLibrary.hpp"

struct MpvHandleOwner {
    MpvApiTable api;
    mpv_handle* handle = nullptr;
    std::unique_ptr<std::shared_ptr<CallbackGate>> wakeupHolder;
    ~MpvHandleOwner() {
        if (handle && api.terminate_destroy) {
            api.terminate_destroy(handle);
            handle = nullptr;
        }
        wakeupHolder.reset();
    }
};

class MpvVideoItem : public QQuickFramebufferObject {
    Q_OBJECT
    Q_PROPERTY(bool engineReady READ engineReady NOTIFY engineErrorChanged)
    Q_PROPERTY(QString engineError READ engineError NOTIFY engineErrorChanged)
    Q_PROPERTY(double position READ position NOTIFY positionChanged)
    Q_PROPERTY(double duration READ duration NOTIFY durationChanged)
    Q_PROPERTY(bool paused READ paused NOTIFY pausedChanged)
    Q_PROPERTY(bool buffering READ buffering NOTIFY bufferingChanged)
    Q_PROPERTY(double volume READ volume WRITE setVolume NOTIFY volumeChanged)
    Q_PROPERTY(double brightness READ brightness WRITE setBrightness NOTIFY brightnessChanged)
    Q_PROPERTY(double speed READ speed WRITE setSpeed NOTIFY speedChanged)
    Q_PROPERTY(QString aspectMode READ aspectMode WRITE setAspectMode NOTIFY aspectModeChanged)
    Q_PROPERTY(double cornerRadius READ cornerRadius WRITE setCornerRadius NOTIFY cornerRadiusChanged)
    Q_PROPERTY(QString videoInfo READ videoInfo NOTIFY mediaMetadataChanged)
    Q_PROPERTY(QVariantList audioTracks READ audioTracks NOTIFY tracksChanged)
    Q_PROPERTY(QVariantList subtitleTracks READ subtitleTracks NOTIFY tracksChanged)
    Q_PROPERTY(int currentAudioId READ currentAudioId NOTIFY tracksChanged)
    Q_PROPERTY(int currentSubtitleId READ currentSubtitleId NOTIFY tracksChanged)
    Q_PROPERTY(double audioDelay READ audioDelay WRITE setAudioDelay NOTIFY delayChanged)
    Q_PROPERTY(double subDelay READ subDelay WRITE setSubDelay NOTIFY delayChanged)
    Q_PROPERTY(QString preferredAudioLang READ preferredAudioLang WRITE setPreferredAudioLang NOTIFY trackPrefsChanged)
    Q_PROPERTY(QString preferredSubtitleLang READ preferredSubtitleLang WRITE setPreferredSubtitleLang NOTIFY trackPrefsChanged)

public:
    explicit MpvVideoItem(QQuickItem* parent = nullptr);
    ~MpvVideoItem() override;

    Renderer* createRenderer() const override;

    bool engineReady() const { return m_session && m_session->handle != nullptr; }
    QString engineError() const { return m_engineError; }
    double position() const { return m_position; }
    double duration() const { return m_duration; }
    bool paused() const { return m_paused; }
    bool buffering() const { return m_buffering; }
    double volume() const { return m_volume; }
    double brightness() const { return m_brightness; }
    double speed() const { return m_speed; }
    QString aspectMode() const { return m_aspectMode; }
    double cornerRadius() const { return m_cornerRadius; }
    QString videoInfo() const { return m_videoInfo; }
    QVariantList audioTracks() const { return m_audioTracks; }
    QVariantList subtitleTracks() const { return m_subtitleTracks; }
    int currentAudioId() const { return m_currentAid; }
    int currentSubtitleId() const { return m_currentSid; }
    double audioDelay() const { return m_audioDelay; }
    double subDelay() const { return m_subDelay; }
    QString preferredAudioLang() const { return m_preferredAudioLang; }
    QString preferredSubtitleLang() const { return m_preferredSubtitleLang; }

    Q_INVOKABLE void loadMedia(const QString& url, double resumeSec = 0.0, const QVariantList& sidecarSubtitles = QVariantList(),
                               const QString& userAgent = QString(), const QString& referrer = QString(), bool isLive = false,
                               bool startPaused = false);
    Q_INVOKABLE void stopMedia();
    Q_INVOKABLE void togglePlayPause();
    Q_INVOKABLE void setPaused(bool pause);
    Q_INVOKABLE void seekAbsolute(double sec);
    Q_INVOKABLE void seekRelative(double deltaSec);
    Q_INVOKABLE void setVolume(double vol);
    Q_INVOKABLE void setBrightness(double percent);
    Q_INVOKABLE void resetBrightness() { setBrightness(100.0); }
    Q_INVOKABLE void setSpeed(double rate);
    Q_INVOKABLE void setAspectMode(const QString& mode);
    Q_INVOKABLE void setCornerRadius(double radius);
    Q_INVOKABLE void cycleAspectMode();
    Q_INVOKABLE void setAudioTrack(int id);
    Q_INVOKABLE void setSubtitleTrack(int id); // 0 disables subtitles
    Q_INVOKABLE void setAudioDelay(double sec);
    Q_INVOKABLE void setSubDelay(double sec);
    Q_INVOKABLE void setPreferredAudioLang(const QString& lang);
    Q_INVOKABLE void setPreferredSubtitleLang(const QString& lang);
    Q_INVOKABLE void addExternalSubtitle(const QString& url, const QString& title = QString(), const QString& lang = QString());

    mpv_handle* handle() const { return m_session ? m_session->handle : nullptr; }

public slots:
    void onMpvEvents();
    void onRendererReady();

signals:
    void engineErrorChanged();
    void positionChanged();
    void durationChanged();
    void pausedChanged();
    void bufferingChanged();
    void volumeChanged();
    void brightnessChanged();
    void speedChanged();
    void aspectModeChanged();
    void cornerRadiusChanged();
    void mediaMetadataChanged();
    void tracksChanged();
    void delayChanged();
    void trackPrefsChanged();
    void progressReportDue(qint64 positionMs, qint64 durationMs);
    void playbackFinished(bool reachedEof, const QString& error);

private:
    friend class MpvRenderer;

    void issueLoadFile(const QString& url, const QString& userAgent, const QString& referrer, bool isLive);
    void handlePropertyChange(mpv_event_property* prop);
    void updateTracksFromNode(const mpv_node& node);
    void updateTrackSelection(bool isAudio, int selectedId);
    void emitUpdatedVideoInfo();
    void attachPendingSubtitles();

    MpvApiTable m_api;
    std::shared_ptr<MpvHandleOwner> m_session;
    std::shared_ptr<CallbackGate> m_gate;
    std::shared_ptr<std::atomic<bool>> m_renderActive;
    mpv_handle* m_mpv = nullptr;
    QString m_engineError;

    double m_position = 0.0;
    double m_duration = 0.0;
    bool m_paused = true;
    bool m_buffering = false;
    double m_volume = 100.0;
    double m_brightness = 100.0;
    double m_speed = 1.0;
    QElapsedTimer m_seekChainClock;
    double m_seekPendingTarget = -1.0;
    QString m_aspectMode = QStringLiteral("fit");
    double m_cornerRadius = 0.0;
    QString m_videoInfo;
    int64_t m_videoW = 0;
    int64_t m_videoH = 0;
    QString m_videoCodec;
    QString m_hwdecCurrent;
    QVariantList m_audioTracks;
    QVariantList m_subtitleTracks;
    int m_currentAid = 0;
    int m_currentSid = 0;
    double m_audioDelay = 0.0;
    double m_subDelay = 0.0;
    QString m_preferredAudioLang;
    QString m_preferredSubtitleLang;
    bool m_audioPrefApplied = false;
    bool m_subPrefApplied = false;
    bool m_eofEmitted = false;

    bool m_renderReady = false;
    QString m_deferredUrl;
    QString m_deferredUA;
    QString m_deferredRef;
    bool m_deferredLive = false;
    double m_pendingResumeSec = 0.0;
    QVariantList m_pendingSubtitles;
    QTimer m_progressTimer;
};
