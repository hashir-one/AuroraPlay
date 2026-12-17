#include <QDateTime>
#include <QDir>
#include <QFile>
#include <QGuiApplication>
#include <QIcon>
#include <QMutex>
#include <QMutexLocker>
#include <QQmlApplicationEngine>
#include <QQmlComponent>
#include <QQmlContext>
#include <QQuickStyle>
#include <QQuickWindow>
#include <QSize>
#include <QStandardPaths>
#include <QSurfaceFormat>
#include <QTextStream>
#include <cstdio>
#ifdef Q_OS_WIN
#include <windows.h>
#endif

#include "core/AppConfigStore.hpp"
#include "core/AppController.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/DesktopUpdater.hpp"
#include "core/DownloadManager.hpp"
#include "core/LocalFailoverProxy.hpp"
#include "core/ThumbnailImageProvider.hpp"
#include "core/VlcLauncher.hpp"
#include "platform/FramelessWindowHelper.hpp"
#include "player/MpvVideoItem.hpp"

namespace {
QMutex& logMutex() {
    static QMutex mu;
    return mu;
}

const char* msgLevelTag(QtMsgType type) {
    switch (type) {
    case QtInfoMsg: return "INFO";
    case QtWarningMsg: return "WARN";
    case QtCriticalMsg: return "ERR ";
    case QtFatalMsg: return "FATL";
    default: return "DBG ";
    }
}

void desktopLogHandler(QtMsgType type, const QMessageLogContext&, const QString& msg) {
    if (type == QtDebugMsg) return;
    QMutexLocker lk(&logMutex());
    static QFile* logFile = []() {
        QString d = QStandardPaths::writableLocation(QStandardPaths::AppLocalDataLocation);
        if (d.isEmpty()) d = QDir::tempPath();
        QDir().mkpath(d);
        auto* f = new QFile(QDir(d).filePath(QStringLiteral("desktop.log")));
        f->open(QIODevice::WriteOnly | QIODevice::Append | QIODevice::Text);
        return f;
    }();
    if (!logFile->isOpen()) {
        logFile->open(QIODevice::WriteOnly | QIODevice::Append | QIODevice::Text);
    }
    if (logFile->isOpen()) {
        QTextStream ts(logFile);
        ts << '[' << QDateTime::currentDateTime().toString(QStringLiteral("yyyy-MM-dd HH:mm:ss"))
           << "] [" << msgLevelTag(type) << "] " << msg << '\n';
        if (type == QtCriticalMsg || type == QtFatalMsg) {
            ts.flush();
        }
    }
}
} // namespace

int main(int argc, char* argv[]) {
    bool verifyQmlOnly = false;
    for (int i = 1; i < argc; ++i) {
        if (QString::fromLocal8Bit(argv[i]) == QStringLiteral("--verify-qml")) {
            verifyQmlOnly = true;
            break;
        }
    }
    qInstallMessageHandler(desktopLogHandler);
    if (verifyQmlOnly) {
#ifdef Q_OS_WIN
        if (AttachConsole(ATTACH_PARENT_PROCESS)) {
            FILE* dummy = nullptr;
            freopen_s(&dummy, "CONOUT$", "w", stdout);
            freopen_s(&dummy, "CONOUT$", "w", stderr);
        }
#endif
    }
    QQuickStyle::setStyle(QStringLiteral("Basic"));
    if (!verifyQmlOnly) {
        // Opaque double-buffered OpenGL RHI locked to VSync prevents DWM fullscreen compositing stalls
        QSurfaceFormat glFmt;
        glFmt.setRenderableType(QSurfaceFormat::OpenGL);
        glFmt.setSwapBehavior(QSurfaceFormat::DoubleBuffer);
        glFmt.setSwapInterval(1);
        glFmt.setAlphaBufferSize(0);
        QSurfaceFormat::setDefaultFormat(glFmt);
        QQuickWindow::setGraphicsApi(QSGRendererInterface::OpenGL);
    }

    QGuiApplication app(argc, argv);
    app.setApplicationName(QStringLiteral("AuroraPlay Desktop"));
    app.setOrganizationName(QStringLiteral("AuroraPlay"));
    app.setApplicationVersion(QStringLiteral(AURORAPLAY_DESKTOP_VERSION));
    {
        QIcon appIcon;
        for (const int sz : {16, 24, 32, 48, 64, 128, 256}) {
            appIcon.addFile(
                QStringLiteral(":/qt/qml/AuroraPlayDesktop/resources/icons/auroraplay_%1.png").arg(sz),
                QSize(sz, sz));
        }
        appIcon.addFile(QStringLiteral(":/qt/qml/AuroraPlayDesktop/resources/icons/auroraplay.svg"));
        app.setWindowIcon(appIcon);
    }

    qmlRegisterType<MpvVideoItem>("AuroraPlayDesktop", 1, 0, "MpvVideoItem");
    qmlRegisterUncreatableType<MusicController>("AuroraPlayDesktop", 1, 0, "MusicController",
                                                QStringLiteral("Accessed via App.music"));

    AppConfigStore config(verifyQmlOnly ? (QDir::tempPath() + QStringLiteral("/auroraplay-qmlcheck")) : QString());
    if (!verifyQmlOnly) {
        const QString logPath = QDir(config.configDir()).filePath(QStringLiteral("desktop.log"));
        const QString prevPath = QDir(config.configDir()).filePath(QStringLiteral("desktop.prev.log"));
        if (QFile::exists(logPath)) {
            QFile::remove(prevPath);
            QFile::rename(logPath, prevPath);
        }
        QFile f(logPath);
        if (f.open(QIODevice::WriteOnly | QIODevice::Truncate | QIODevice::Text)) {
            QTextStream ts(&f);
            ts << '[' << QDateTime::currentDateTime().toString(QStringLiteral("yyyy-MM-dd HH:mm:ss"))
               << "] [INFO] AuroraPlay Desktop startup v" << AURORAPLAY_DESKTOP_VERSION
               << " (defaultServer=" << config.serverUrl() << ")\n";
            ts.flush();
        }
    }
    AuroraApiClient api(&config);
    LocalFailoverProxy proxy;
    if (!verifyQmlOnly) {
        proxy.start();
    }
    DownloadManager downloads(&config, &proxy);
    VlcLauncher vlc;
    DesktopUpdater updater(&config);
    AppController controller(&config, &api, &proxy, &downloads, &vlc, &updater);
    FramelessWindowHelper windowHelper;

    QObject::connect(&updater, &DesktopUpdater::readyToRestartForUpdate, &app, &QGuiApplication::quit);

    QQmlApplicationEngine engine;
    auto* thumbProvider = new ThumbnailImageProvider(config.thumbCacheDir());
    auto syncThumbAuth = [&config, thumbProvider]() {
        thumbProvider->setAuthContext(config.serverUrl(), config.authToken());
    };
    syncThumbAuth();
    QObject::connect(&controller, &AppController::sessionChanged, &app, syncThumbAuth);
    QObject::connect(&controller, &AppController::settingsChanged, &app, syncThumbAuth);
    engine.addImageProvider(QStringLiteral("thumb"), thumbProvider);
    engine.rootContext()->setContextProperty(QStringLiteral("App"), &controller);
    engine.rootContext()->setContextProperty(QStringLiteral("WindowHelper"), &windowHelper);
    QObject::connect(&engine, &QQmlEngine::warnings, &app, [](const QList<QQmlError>& errs) {
        for (const auto& e : errs) qWarning("%s", qPrintable(e.toString()));
    });

    if (verifyQmlOnly) {
        const QStringList qmlUrls = {
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/Main.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/SidebarRail.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/TitleBar.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/QuickSearchModal.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/MusicMiniDock.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/MusicStageOverlay.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/TasteOnboardingDialog.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/AuroraIcon.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/EqBarsIndicator.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/components/EqSpectrumVisualizer.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/LoginPage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/ProfilePickerPage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/HomePage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/MusicPage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/CatalogPage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/TitleDetailPage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/TheaterPlayerPage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/LiveTvPage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/DownloadsPage.qml"),
            QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/pages/SettingsPage.qml"),
        };
        const QString verifyDir = QDir::tempPath() + QStringLiteral("/auroraplay-qmlcheck");
        QDir().mkpath(verifyDir);
        QFile verifyLog(QDir(verifyDir).filePath(QStringLiteral("verify.log")));
        verifyLog.open(QIODevice::WriteOnly | QIODevice::Truncate | QIODevice::Text);
        QTextStream vts(&verifyLog);

        int failures = 0;
        for (const QString& qmlUrl : qmlUrls) {
            QQmlComponent comp(&engine, QUrl(qmlUrl));
            if (comp.isError()) {
                ++failures;
                for (const QQmlError& e : comp.errors()) {
                    const QString line = QStringLiteral("QML ERROR [%1]: %2").arg(qmlUrl, e.toString());
                    std::fprintf(stderr, "%s\n", qPrintable(line));
                    vts << line << '\n';
                }
            }
        }
        if (failures > 0) {
            vts << "FAILED count=" << failures << '\n';
            vts.flush();
            return 1;
        }
        vts << "Verified " << qmlUrls.size() << " QML components cleanly.\n";
        vts.flush();
        std::fprintf(stdout, "Verified %d QML components cleanly.\n", static_cast<int>(qmlUrls.size()));
        return 0;
    }

    const QUrl url(QStringLiteral("qrc:/qt/qml/AuroraPlayDesktop/qml/Main.qml"));
    QObject::connect(&engine, &QQmlApplicationEngine::objectCreationFailed, &app, []() {
        qCritical("QML objectCreationFailed!");
        QCoreApplication::exit(-1);
    }, Qt::QueuedConnection);
    engine.load(url);

    controller.bootstrap();
    return app.exec();
}
