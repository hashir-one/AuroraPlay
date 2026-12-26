#pragma once

#include <QAbstractNativeEventFilter>
#include <QObject>
#include <QPointer>
#include <QWindow>

class FramelessWindowHelper : public QObject, public QAbstractNativeEventFilter {
    Q_OBJECT
    Q_PROPERTY(int titleBarHeight READ titleBarHeight WRITE setTitleBarHeight NOTIFY titleBarHeightChanged)
    Q_PROPERTY(int dragExcludeLeft READ dragExcludeLeft WRITE setDragExcludeLeft NOTIFY dragRegionChanged)
    Q_PROPERTY(int dragExcludeRight READ dragExcludeRight WRITE setDragExcludeRight NOTIFY dragRegionChanged)
    Q_PROPERTY(int windowCornerRadius READ windowCornerRadius CONSTANT)
    Q_PROPERTY(bool nativeRoundedCorners READ nativeRoundedCorners CONSTANT)
    Q_PROPERTY(QString gpuRenderer READ gpuRenderer NOTIFY gpuInfoChanged)
    Q_PROPERTY(QString powerGpuMode READ powerGpuMode NOTIFY gpuInfoChanged)

public:
    explicit FramelessWindowHelper(QObject* parent = nullptr);
    ~FramelessWindowHelper() override;

    static QString applyPowerGpuPreference(const QString& exePath);

    Q_INVOKABLE void attach(QWindow* window);
    Q_INVOKABLE void setGpuRenderer(const QString& renderer);
    Q_INVOKABLE void applyThemeChrome(bool dark);
    Q_INVOKABLE void startSystemDrag();
    Q_INVOKABLE void toggleMaximizeRestore();
    Q_INVOKABLE void setAlwaysOnTop(bool topMost);
    Q_INVOKABLE void releaseGpuResources();

    int titleBarHeight() const { return m_titleBarHeight; }
    void setTitleBarHeight(int h);

    int dragExcludeLeft() const { return m_dragExcludeLeft; }
    void setDragExcludeLeft(int w);

    int dragExcludeRight() const { return m_dragExcludeRight; }
    void setDragExcludeRight(int w);

    int windowCornerRadius() const { return m_windowCornerRadius; }
    bool nativeRoundedCorners() const { return m_nativeRoundedCorners; }
    QString gpuRenderer() const { return m_gpuRenderer; }
    QString powerGpuMode() const { return m_powerGpuMode; }

    bool nativeEventFilter(const QByteArray& eventType, void* message, qintptr* result) override;

signals:
    void titleBarHeightChanged();
    void dragRegionChanged();
    void gpuInfoChanged();
    void powerGpuModeChanged(const QString& toastMessage);

private:
    void updateWindowCornerRegion();
    void applyWindowIcons();

    QPointer<QWindow> m_window;
    int m_titleBarHeight = 52;
    int m_dragExcludeLeft = 0;
    int m_dragExcludeRight = 0;
    int m_windowCornerRadius = 0;
    bool m_nativeRoundedCorners = false;
    QString m_gpuRenderer;
    QString m_powerGpuMode;
    int m_lastAcLineStatus = -1;
    void* m_smallIcon = nullptr;
    void* m_bigIcon = nullptr;
    int m_lastRgnW = -1;
    int m_lastRgnH = -1;
    int m_lastRgnDiam = -1;
    bool m_lastRgnCleared = false;
};
