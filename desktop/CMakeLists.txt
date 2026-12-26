cmake_minimum_required(VERSION 3.24)
project(AuroraPlayDesktop VERSION 1.7.5 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

set(CMAKE_AUTOMOC ON)
set(CMAKE_AUTORCC ON)

if(WIN32)
    add_compile_definitions(NOMINMAX WIN32_LEAN_AND_MEAN UNICODE _UNICODE)
    if(MSVC)
        add_compile_options(/utf-8 /W3 /permissive- /guard:cf)
    endif()
endif()

find_package(Qt6 REQUIRED COMPONENTS
    Core
    Gui
    Qml
    Quick
    QuickControls2
    Network
    Concurrent
    OpenGL
    Svg
    Test
)

qt_standard_project_setup(REQUIRES 6.8)

set(LIBMPV_INCLUDE_DIR "${CMAKE_CURRENT_SOURCE_DIR}/third_party/libmpv/include" CACHE PATH "Path to libmpv headers")

add_library(auroraplay_core STATIC
    src/core/AppConfigStore.hpp
    src/core/AppConfigStore.cpp
    src/core/DpapiVault.hpp
    src/core/DpapiVault.cpp
    src/core/PersonalChannelController.hpp
    src/core/PersonalChannelController.cpp
    src/core/DriveController.hpp
    src/core/DriveController.cpp
    src/core/AuroraApiClient.hpp
    src/core/AuroraApiClient.cpp
    src/core/LocalFailoverProxy.hpp
    src/core/LocalFailoverProxy.cpp
    src/core/DownloadManager.hpp
    src/core/DownloadManager.cpp
    src/core/Id3TagWriter.hpp
    src/core/Id3TagWriter.cpp
    src/core/RemovableDrives.hpp
    src/core/RemovableDrives.cpp
    src/core/SongDeduplicator.hpp
    src/core/SongDeduplicator.cpp
    src/core/PlaylistImportParser.hpp
    src/core/PlaylistImportParser.cpp
    src/core/SpotifyClient.hpp
    src/core/SpotifyClient.cpp
    src/core/MusicMp3Exporter.hpp
    src/core/MusicMp3Exporter.cpp
    src/core/BulkMusicStudioController.hpp
    src/core/BulkMusicStudioController.cpp
    src/core/VlcLauncher.hpp
    src/core/VlcLauncher.cpp
    src/core/DesktopUpdater.hpp
    src/core/DesktopUpdater.cpp
    src/core/ThumbnailImageProvider.hpp
    src/core/ThumbnailImageProvider.cpp
    src/player/MpvLibrary.hpp
    src/player/MpvLibrary.cpp
    src/player/MpvAudioPlayer.hpp
    src/player/MpvAudioPlayer.cpp
    src/player/AudioSpectrumAnalyzer.hpp
    src/player/AudioSpectrumAnalyzer.cpp
    src/core/MusicController.hpp
    src/core/MusicController.cpp
    src/core/RealtimeSyncClient.hpp
    src/core/RealtimeSyncClient.cpp
    src/core/AppController.hpp
    src/core/AppController.cpp
)

target_compile_definitions(auroraplay_core PUBLIC
    AURORAPLAY_DESKTOP_VERSION="${PROJECT_VERSION}"
)

target_include_directories(auroraplay_core PUBLIC
    "${CMAKE_CURRENT_SOURCE_DIR}/src"
    "${LIBMPV_INCLUDE_DIR}"
)

target_link_libraries(auroraplay_core PUBLIC
    Qt6::Core
    Qt6::Gui
    Qt6::Qml
    Qt6::Quick
    Qt6::Network
    Qt6::Concurrent
)

if(WIN32)
    target_link_libraries(auroraplay_core PUBLIC windowscodecs ole32 crypt32 bcrypt)
endif()

qt_add_executable(AuroraPlay WIN32
    src/main.cpp
    src/platform/FramelessWindowHelper.hpp
    src/platform/FramelessWindowHelper.cpp
    src/player/MpvVideoItem.hpp
    src/player/MpvVideoItem.cpp
    resources/auroraplay.rc
    resources/auroraplay.manifest
)

if(MSVC)
    target_link_options(AuroraPlay PRIVATE
        /GUARD:CF
        /HIGHENTROPYVA
        /DYNAMICBASE
        /NXCOMPAT
        /CETCOMPAT
    )
endif()

target_include_directories(AuroraPlay PRIVATE
    "${CMAKE_CURRENT_SOURCE_DIR}/src"
    "${LIBMPV_INCLUDE_DIR}"
)

target_link_libraries(AuroraPlay PRIVATE
    auroraplay_core
    Qt6::QuickControls2
    Qt6::OpenGL
    Qt6::Svg
)

if(WIN32)
    target_link_libraries(AuroraPlay PRIVATE dwmapi user32 shell32 gdi32 advapi32)
endif()

set_source_files_properties(qml/theme/Theme.qml PROPERTIES
    QT_QML_SINGLETON_TYPE TRUE
)

qt_add_qml_module(AuroraPlay
    URI AuroraPlayDesktop
    VERSION 1.0
    NO_LINT
    QML_FILES
        qml/Main.qml
        qml/theme/Theme.qml
        qml/components/AuroraCrest.qml
        qml/components/AuroraWordmark.qml
        qml/components/ProfileAvatarBadge.qml
        qml/components/SplashOverlay.qml
        qml/components/GlassPanel.qml
        qml/components/GoldButton.qml
        qml/components/AuroraIcon.qml
        qml/components/EqBarsIndicator.qml
        qml/components/EqSpectrumVisualizer.qml
        qml/components/PlayPauseIcon.qml
        qml/components/SmoothScrollBehavior.qml
        qml/components/PosterCard.qml
        qml/components/ContinueCard.qml
        qml/components/HorizontalShelf.qml
        qml/components/QuickSearchModal.qml
        qml/components/JoinPartyModal.qml
        qml/components/PersonalChannelWizard.qml
        qml/components/PersonalPairingModal.qml
        qml/components/DriveSetupWizard.qml
        qml/components/DriveBranchSheet.qml
        qml/components/BatchMp3Dialog.qml
        qml/components/Mp3QueueBar.qml
        qml/components/SpotifyConnectorDialog.qml
        qml/components/StudioAddSongsDialog.qml
        qml/components/StudioFloatingDock.qml
        qml/components/ActivityPopover.qml
        qml/components/ProfileMenuPopover.qml
        qml/components/ShortcutCheatSheetModal.qml
        qml/components/TheaterOverflowMenu.qml
        qml/components/MusicMiniDock.qml
        qml/components/MusicStageOverlay.qml
        qml/components/TasteOnboardingDialog.qml
        qml/components/RoundedSurface.qml
        qml/components/SidebarRail.qml
        qml/components/TitleBar.qml
        qml/pages/LoginPage.qml
        qml/pages/ProfilePickerPage.qml
        qml/pages/HomePage.qml
        qml/pages/MusicPage.qml
        qml/pages/Mp3StudioPage.qml
        qml/pages/DrivePage.qml
        qml/pages/CatalogPage.qml
        qml/pages/TitleDetailPage.qml
        qml/pages/TheaterPlayerPage.qml
        qml/pages/LiveTvPage.qml
        qml/pages/DownloadsPage.qml
        qml/pages/SettingsPage.qml
    RESOURCES
        resources/icons/auroraplay.svg
        resources/icons/auroraplay_16.png
        resources/icons/auroraplay_24.png
        resources/icons/auroraplay_32.png
        resources/icons/auroraplay_48.png
        resources/icons/auroraplay_64.png
        resources/icons/auroraplay_128.png
        resources/icons/auroraplay_256.png
        resources/splash/splash_bg_dark.png
        resources/splash/splash_bg_light.png
        resources/shaders/aurora_splash.frag.qsb
)

# Copy bundled libmpv-2.dll beside built AuroraPlay.exe for local testing if available
if(EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/third_party/libmpv/libmpv-2.dll")
    add_custom_command(TARGET AuroraPlay POST_BUILD
        COMMAND ${CMAKE_COMMAND} -E copy_if_different
            "${CMAKE_CURRENT_SOURCE_DIR}/third_party/libmpv/libmpv-2.dll"
            "$<TARGET_FILE_DIR:AuroraPlay>/libmpv-2.dll"
    )
endif()

enable_testing()

add_executable(auroraplay_tests
    tests/AuroraCoreTests.hpp
    tests/test_core.cpp
)

target_include_directories(auroraplay_tests PRIVATE
    "${CMAKE_CURRENT_SOURCE_DIR}/src"
)

target_link_libraries(auroraplay_tests PRIVATE
    auroraplay_core
    Qt6::Test
)

if(MSVC)
    target_link_options(auroraplay_tests PRIVATE
        /GUARD:CF
        /HIGHENTROPYVA
        /DYNAMICBASE
        /NXCOMPAT
    )
endif()

add_test(NAME AuroraPlayCoreTests COMMAND auroraplay_tests)
