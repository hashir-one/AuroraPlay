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

public:
    explicit FramelessWindowHelper(QObject* parent = nullptr);
    ~FramelessWindowHelper() override;

    Q_INVOKABLE void attach(QWindow* window);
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

    bool nativeEventFilter(const QByteArray& eventType, void* message, qintptr* result) override;

signals:
    void titleBarHeightChanged();
    void dragRegionChanged();

private:
    QPointer<QWindow> m_window;
    int m_titleBarHeight = 52;
    int m_dragExcludeLeft = 0;
    int m_dragExcludeRight = 0;
};
