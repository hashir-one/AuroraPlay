#include "platform/FramelessWindowHelper.hpp"

#include <QCoreApplication>
#include <QDir>
#include <QQuickWindow>

#ifdef Q_OS_WIN
#include <windows.h>
#include <windowsx.h>
#include <dwmapi.h>

namespace {
constexpr int kAppIconResId = 101;

DWORD queryWindowsBuildNumber() {
    using RtlGetVersionFn = LONG(WINAPI*)(OSVERSIONINFOW*);
    HMODULE ntdll = GetModuleHandleW(L"ntdll.dll");
    if (!ntdll) return 0;
    auto fn = reinterpret_cast<RtlGetVersionFn>(GetProcAddress(ntdll, "RtlGetVersion"));
    if (!fn) return 0;
    OSVERSIONINFOW vi{};
    vi.dwOSVersionInfoSize = sizeof(vi);
    if (fn(&vi) != 0) return 0;
    return vi.dwBuildNumber;
}

bool writeUserGpuPreference(const QString& exePath, int gpuPref) {
    if (exePath.isEmpty()) return false;
    const QString nativeExe = QDir::toNativeSeparators(exePath);
    const QString val = QStringLiteral("GpuPreference=%1;").arg(gpuPref);
    HKEY hKey = nullptr;
    const LONG rc = RegCreateKeyExW(
        HKEY_CURRENT_USER,
        L"Software\\Microsoft\\DirectX\\UserGpuPreferences",
        0, nullptr, 0, KEY_SET_VALUE, nullptr, &hKey, nullptr);
    if (rc != ERROR_SUCCESS || !hKey) return false;
    const std::wstring nameW = nativeExe.toStdWString();
    const std::wstring valW = val.toStdWString();
    const DWORD bytes = static_cast<DWORD>((valW.size() + 1) * sizeof(wchar_t));
    const LONG setRc = RegSetValueExW(
        hKey, nameW.c_str(), 0, REG_SZ,
        reinterpret_cast<const BYTE*>(valW.c_str()), bytes);
    RegCloseKey(hKey);
    return setRc == ERROR_SUCCESS;
}
} // namespace
#endif

QString FramelessWindowHelper::applyPowerGpuPreference(const QString& exePath) {
#ifdef Q_OS_WIN
    SYSTEM_POWER_STATUS sps{};
    if (!GetSystemPowerStatus(&sps)) {
        return QStringLiteral("System Default");
    }
    if (sps.ACLineStatus == 1) {
        writeUserGpuPreference(exePath, 2); // High Performance (Dedicated GPU)
        return QStringLiteral("AC Charger \u2192 Dedicated GPU");
    }
    if (sps.ACLineStatus == 0) {
        writeUserGpuPreference(exePath, 1); // Power Saving (Integrated GPU)
        return QStringLiteral("Battery \u2192 Integrated GPU");
    }
    return QStringLiteral("System Default");
#else
    Q_UNUSED(exePath);
    return QStringLiteral("System Default");
#endif
}

FramelessWindowHelper::FramelessWindowHelper(QObject* parent) : QObject(parent) {
#ifdef Q_OS_WIN
    const DWORD build = queryWindowsBuildNumber();
    m_nativeRoundedCorners = (build >= 22000);
    m_windowCornerRadius = m_nativeRoundedCorners ? 8 : 12;
    SYSTEM_POWER_STATUS sps{};
    if (GetSystemPowerStatus(&sps)) {
        m_lastAcLineStatus = sps.ACLineStatus;
        if (sps.ACLineStatus == 1) m_powerGpuMode = QStringLiteral("AC Charger \u2192 Dedicated GPU");
        else if (sps.ACLineStatus == 0) m_powerGpuMode = QStringLiteral("Battery \u2192 Integrated GPU");
        else m_powerGpuMode = QStringLiteral("System Default");
    }
#endif
    if (auto* app = QCoreApplication::instance()) {
        app->installNativeEventFilter(this);
    }
}

FramelessWindowHelper::~FramelessWindowHelper() {
    if (QCoreApplication::instance()) {
        QCoreApplication::instance()->removeNativeEventFilter(this);
    }
#ifdef Q_OS_WIN
    if (m_smallIcon) { DestroyIcon(reinterpret_cast<HICON>(m_smallIcon)); m_smallIcon = nullptr; }
    if (m_bigIcon) { DestroyIcon(reinterpret_cast<HICON>(m_bigIcon)); m_bigIcon = nullptr; }
#endif
}

void FramelessWindowHelper::setGpuRenderer(const QString& renderer) {
    const QString trimmed = renderer.trimmed();
    if (m_gpuRenderer != trimmed) {
        m_gpuRenderer = trimmed;
        emit gpuInfoChanged();
    }
}

void FramelessWindowHelper::applyWindowIcons() {
#ifdef Q_OS_WIN
    if (!m_window || !m_window->handle()) return;
    HWND hwnd = reinterpret_cast<HWND>(m_window->winId());
    if (!hwnd) return;
    HINSTANCE hInst = GetModuleHandleW(nullptr);
    const int smCx = GetSystemMetrics(SM_CXSMICON);
    const int smCy = GetSystemMetrics(SM_CYSMICON);
    const int bigCx = GetSystemMetrics(SM_CXICON);
    const int bigCy = GetSystemMetrics(SM_CYICON);

    if (HICON hSmall = reinterpret_cast<HICON>(
            LoadImageW(hInst, MAKEINTRESOURCEW(kAppIconResId), IMAGE_ICON, smCx, smCy, LR_DEFAULTCOLOR))) {
        if (m_smallIcon) DestroyIcon(reinterpret_cast<HICON>(m_smallIcon));
        m_smallIcon = hSmall;
        SendMessageW(hwnd, WM_SETICON, ICON_SMALL, reinterpret_cast<LPARAM>(hSmall));
    }
    if (HICON hBig = reinterpret_cast<HICON>(
            LoadImageW(hInst, MAKEINTRESOURCEW(kAppIconResId), IMAGE_ICON, bigCx, bigCy, LR_DEFAULTCOLOR))) {
        if (m_bigIcon) DestroyIcon(reinterpret_cast<HICON>(m_bigIcon));
        m_bigIcon = hBig;
        SendMessageW(hwnd, WM_SETICON, ICON_BIG, reinterpret_cast<LPARAM>(hBig));
    }
#endif
}

void FramelessWindowHelper::attach(QWindow* window) {
    if (m_window && m_window != window) {
        QObject::disconnect(m_window, nullptr, this, nullptr);
    }
    m_window = window;
    m_lastRgnW = -1;
    m_lastRgnH = -1;
    m_lastRgnDiam = -1;
    m_lastRgnCleared = false;
    if (!window) {
        return;
    }
    QObject::connect(window, &QWindow::windowStateChanged, this, [this](Qt::WindowState) {
        updateWindowCornerRegion();
    }, Qt::UniqueConnection);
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

    if (m_nativeRoundedCorners) {
        // DWMWA_WINDOW_CORNER_PREFERENCE = 33, DWMWCP_ROUND = 2 (Windows 11)
        const DWORD cornerPref = 2;
        DwmSetWindowAttribute(hwnd, 33, &cornerPref, sizeof(cornerPref));
    }

    SetWindowPos(hwnd, nullptr, 0, 0, 0, 0,
                 SWP_FRAMECHANGED | SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE);
    applyWindowIcons();
    updateWindowCornerRegion();
#endif
}

void FramelessWindowHelper::updateWindowCornerRegion() {
#ifdef Q_OS_WIN
    if (!m_window || !m_window->handle()) return;
    HWND hwnd = reinterpret_cast<HWND>(m_window->winId());
    if (!hwnd) return;
    if (m_nativeRoundedCorners) {
        if (!m_lastRgnCleared) {
            SetWindowRgn(hwnd, nullptr, TRUE);
            m_lastRgnCleared = true;
            m_lastRgnW = m_lastRgnH = m_lastRgnDiam = -1;
        }
        return;
    }
    if (IsZoomed(hwnd) || IsIconic(hwnd) || (m_window->windowState() & Qt::WindowFullScreen)) {
        if (!m_lastRgnCleared) {
            SetWindowRgn(hwnd, nullptr, TRUE);
            m_lastRgnCleared = true;
            m_lastRgnW = m_lastRgnH = m_lastRgnDiam = -1;
        }
        return;
    }
    RECT wr{};
    if (!GetWindowRect(hwnd, &wr)) return;
    const int w = wr.right - wr.left;
    const int h = wr.bottom - wr.top;
    if (w <= 0 || h <= 0) return;
    const qreal dpr = m_window->devicePixelRatio();
    const int diam = qMax(2, qRound(m_windowCornerRadius * dpr) * 2);
    if (!m_lastRgnCleared && w == m_lastRgnW && h == m_lastRgnH && diam == m_lastRgnDiam) {
        return;
    }
    HRGN rgn = CreateRoundRectRgn(0, 0, w + 1, h + 1, diam, diam);
    if (rgn) {
        if (SetWindowRgn(hwnd, rgn, TRUE) != 0) {
            m_lastRgnW = w;
            m_lastRgnH = h;
            m_lastRgnDiam = diam;
            m_lastRgnCleared = false;
        } else {
            DeleteObject(rgn);
        }
    }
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
    if (msg->message != WM_NCCALCSIZE && msg->message != WM_NCHITTEST &&
        msg->message != WM_SIZE && msg->message != WM_DPICHANGED &&
        msg->message != WM_POWERBROADCAST) {
        return false;
    }
    HWND hwnd = reinterpret_cast<HWND>(m_window->winId());
    if (!hwnd || msg->hwnd != hwnd) {
        return false;
    }

    switch (msg->message) {
    case WM_POWERBROADCAST:
        if (msg->wParam == PBT_APMPOWERSTATUSCHANGE) {
            SYSTEM_POWER_STATUS sps{};
            if (GetSystemPowerStatus(&sps) && sps.ACLineStatus != m_lastAcLineStatus) {
                m_lastAcLineStatus = sps.ACLineStatus;
                m_powerGpuMode = applyPowerGpuPreference(QCoreApplication::applicationFilePath());
                emit gpuInfoChanged();
                if (sps.ACLineStatus == 1) {
                    emit powerGpuModeChanged(QStringLiteral("On AC Charger \u2014 restart AuroraPlay to use Dedicated GPU"));
                } else if (sps.ACLineStatus == 0) {
                    emit powerGpuModeChanged(QStringLiteral("On Battery \u2014 restart AuroraPlay to use Integrated GPU"));
                }
            }
        }
        return false;
    case WM_SIZE:
    case WM_DPICHANGED:
        updateWindowCornerRegion();
        return false;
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
