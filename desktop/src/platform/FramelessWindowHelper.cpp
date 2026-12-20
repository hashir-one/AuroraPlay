#include "platform/FramelessWindowHelper.hpp"

#include <QCoreApplication>
#include <QQuickWindow>

#ifdef Q_OS_WIN
#include <windows.h>
#include <windowsx.h>
#include <dwmapi.h>
#endif

FramelessWindowHelper::FramelessWindowHelper(QObject* parent) : QObject(parent) {
    QCoreApplication::instance()->installNativeEventFilter(this);
}

FramelessWindowHelper::~FramelessWindowHelper() {
    if (QCoreApplication::instance()) {
        QCoreApplication::instance()->removeNativeEventFilter(this);
    }
}

void FramelessWindowHelper::attach(QWindow* window) {
    m_window = window;
    if (!window) {
        return;
    }
#ifdef Q_OS_WIN
    HWND hwnd = reinterpret_cast<HWND>(window->winId());
    if (!hwnd) {
        return;
    }
    // Enable thick frame + minimize/maximize animations so Aero Snap and Win11 Snap Layouts work.
    LONG_PTR style = GetWindowLongPtrW(hwnd, GWL_STYLE);
    style |= WS_THICKFRAME | WS_CAPTION | WS_MAXIMIZEBOX | WS_MINIMIZEBOX | WS_SYSMENU;
    SetWindowLongPtrW(hwnd, GWL_STYLE, style);

    // Extend client area seamlessly while keeping the 1px DWM drop shadow border.
    MARGINS margins = {1, 1, 1, 1};
    DwmExtendFrameIntoClientArea(hwnd, &margins);

    // DWMWA_WINDOW_CORNER_PREFERENCE = 33, DWMWCP_ROUND = 2 (Windows 11)
    const DWORD cornerPref = 2;
    DwmSetWindowAttribute(hwnd, 33, &cornerPref, sizeof(cornerPref));

    SetWindowPos(hwnd, nullptr, 0, 0, 0, 0,
                 SWP_FRAMECHANGED | SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE);
#endif
}

void FramelessWindowHelper::applyThemeChrome(bool dark) {
#ifdef Q_OS_WIN
    if (!m_window || !m_window->handle()) return;
    HWND hwnd = reinterpret_cast<HWND>(m_window->winId());
    if (!hwnd) return;
    BOOL useDark = dark ? TRUE : FALSE;
    // DWMWA_USE_IMMERSIVE_DARK_MODE = 20
    DwmSetWindowAttribute(hwnd, 20, &useDark, sizeof(useDark));
#else
    Q_UNUSED(dark);
#endif
}

void FramelessWindowHelper::startSystemDrag() {
    if (m_window) {
        m_window->startSystemMove();
    }
}

void FramelessWindowHelper::toggleMaximizeRestore() {
    if (!m_window) return;
    if (m_window->windowState() & Qt::WindowMaximized) {
        m_window->showNormal();
    } else {
        m_window->showMaximized();
    }
}

void FramelessWindowHelper::setAlwaysOnTop(bool topMost) {
    if (!m_window) return;
#ifdef Q_OS_WIN
    HWND hwnd = reinterpret_cast<HWND>(m_window->winId());
    if (hwnd) {
        SetWindowPos(hwnd, topMost ? HWND_TOPMOST : HWND_NOTOPMOST, 0, 0, 0, 0,
                     SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE);
    }
#else
    m_window->setFlag(Qt::WindowStaysOnTopHint, topMost);
#endif
}

void FramelessWindowHelper::releaseGpuResources() {
    if (auto* qw = qobject_cast<QQuickWindow*>(m_window)) {
        qw->releaseResources();
    }
}

void FramelessWindowHelper::setTitleBarHeight(int h) {
    if (m_titleBarHeight != h) {
        m_titleBarHeight = h;
        emit titleBarHeightChanged();
    }
}

void FramelessWindowHelper::setDragExcludeLeft(int w) {
    if (m_dragExcludeLeft != w) {
        m_dragExcludeLeft = w;
        emit dragRegionChanged();
    }
}

void FramelessWindowHelper::setDragExcludeRight(int w) {
    if (m_dragExcludeRight != w) {
        m_dragExcludeRight = w;
        emit dragRegionChanged();
    }
}

bool FramelessWindowHelper::nativeEventFilter(const QByteArray& eventType, void* message, qintptr* result) {
#ifdef Q_OS_WIN
    if (eventType != "windows_generic_MSG" && eventType != "windows_dispatcher_MSG") {
        return false;
    }
    if (!m_window || !m_window->handle() || !result) {
        return false;
    }
    MSG* msg = static_cast<MSG*>(message);
    if (msg->message != WM_NCCALCSIZE && msg->message != WM_NCHITTEST) {
        return false;
    }
    HWND hwnd = reinterpret_cast<HWND>(m_window->winId());
    if (!hwnd || msg->hwnd != hwnd) {
        return false;
    }

    switch (msg->message) {
    case WM_NCCALCSIZE: {
        if (msg->wParam == TRUE) {
            if ((m_window->windowState() & Qt::WindowFullScreen) || IsIconic(hwnd)) {
                *result = 0;
                return true;
            }
            if (IsZoomed(hwnd) && m_window->screen()) {
                auto* params = reinterpret_cast<NCCALCSIZE_PARAMS*>(msg->lParam);
                HMONITOR mon = MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST);
                MONITORINFO mi{};
                mi.cbSize = sizeof(mi);
                if (mon && GetMonitorInfoW(mon, &mi)) {
                    params->rgrc[0] = mi.rcWork;
                    // Inset maximized client rect by 1px when taskbar auto-hides so Windows DWM avoids
                    // exclusive-fullscreen OpenGL flip stalls during desktop UI scrolling.
                    if (EqualRect(&mi.rcWork, &mi.rcMonitor)) {
                        params->rgrc[0].bottom -= 1;
                    }
                }
            }
            *result = 0;
            return true;
        }
        break;
    }
    case WM_NCHITTEST: {
        if (m_window->windowState() & Qt::WindowFullScreen) {
            *result = HTCLIENT;
            return false;
        }
        RECT winRect{};
        GetWindowRect(hwnd, &winRect);
        const int x = GET_X_LPARAM(msg->lParam);
        const int y = GET_Y_LPARAM(msg->lParam);
        const qreal dpr = m_window->devicePixelRatio();
        const int border = static_cast<int>(7 * dpr);

        if (!IsZoomed(hwnd)) {
            const bool left = x < winRect.left + border;
            const bool right = x >= winRect.right - border;
            const bool top = y < winRect.top + border;
            const bool bottom = y >= winRect.bottom - border;

            if (top && left) { *result = HTTOPLEFT; return true; }
            if (top && right) { *result = HTTOPRIGHT; return true; }
            if (bottom && left) { *result = HTBOTTOMLEFT; return true; }
            if (bottom && right) { *result = HTBOTTOMRIGHT; return true; }
            if (left) { *result = HTLEFT; return true; }
            if (right) { *result = HTRIGHT; return true; }
            if (top) { *result = HTTOP; return true; }
            if (bottom) { *result = HTBOTTOM; return true; }
        }

        // Caption drag region is handled explicitly by QML DragHandler / MouseArea so search/buttons never get eaten.
        break;
    }
    default:
        break;
    }
#else
    Q_UNUSED(eventType);
    Q_UNUSED(message);
    Q_UNUSED(result);
#endif
    return false;
}
