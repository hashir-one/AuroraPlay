import QtQuick
import "../theme"

// Flagship Fusion Raymarched 3D Prism Splash (5.4s, click anywhere to skip):
// - Compiled Qt 6 ShaderEffect (.qsb) rendering wavy cyan/emerald/gold aurora curtains, stardust,
//   and a spinning 3D refractive Play Prism with subtle RGB chromatic dispersion & gold specular rim
// - 4 frosted 3D-perspective ecosystem chips orbiting inward & fusing into the prism core
// - Letter-by-letter flip-up AuroraPlay wordmark, "Movies · Series · Live TV · Music" & "Always ad-free" pill
Item {
    id: splash
    signal finished()

    anchors.fill: parent
    z: 200

    property bool dismissing: false
    property real elapsedSec: 0.0
    readonly property real durationSec: 5.4
    readonly property real unitPx: Math.min(width, height * 0.56) / 100.0
    readonly property var titleChars: ["A", "u", "r", "o", "r", "a", "P", "l", "a", "y"]

    function clamp01(x) { return Math.max(0.0, Math.min(1.0, x)); }
    function seg(t, a, b) { return clamp01((t - a) / Math.max(0.0001, b - a)); }
    function easeOutCubic(x) { return 1.0 - Math.pow(1.0 - x, 3); }
    function easeInOutCubic(x) { return x < 0.5 ? 4 * x * x * x : 1.0 - Math.pow(-2 * x + 2, 3) / 2; }
    function easeOutBack(x) { return 1.0 + 2.1 * Math.pow(x - 1.0, 3) + 1.1 * Math.pow(x - 1.0, 2); }

    function dismissNow() {
        if (dismissing) return;
        dismissing = true;
        frameClock.stop();
        fadeOutAnim.start();
    }

    opacity: 1.0
    scale: 1.0

    // Fallback solid background before first shader frame
    Rectangle {
        anchors.fill: parent
        color: Theme.dark ? "#05070C" : "#FBF8F1"
    }

    // Native Qt 6 Compiled GLSL Raymarched ShaderEffect (0% WebEngine overhead!)
    ShaderEffect {
        id: shaderBackdrop
        anchors.fill: parent
        visible: splash.visible
        // Slightly cap resolution on huge monitors for locked 60 FPS on integrated GPUs
        layer.enabled: width > 1280
        layer.textureSize: Qt.size(Math.min(1280, Math.max(320, Math.round(width * 0.72))),
                                   Math.min(800, Math.max(200, Math.round(height * 0.72))))
        layer.smooth: true

        property vector2d uResolution: Qt.vector2d(Math.max(1, width), Math.max(1, height))
        property real uTime: splash.elapsedSec
        property real uForm: {
            var f = splash.seg(splash.elapsedSec, 2.55, 3.55);
            return f > 0.0 ? splash.easeOutBack(f) : 0.0;
        }
        property real uRotY: {
            var spin = (1.0 - splash.easeOutCubic(splash.seg(splash.elapsedSec, 2.55, 4.35))) * 6.2832;
            var sway = 0.30 * Math.sin((splash.elapsedSec - 4.35) * 1.35) * splash.seg(splash.elapsedSec, 3.85, 4.65);
            return spin + sway;
        }
        property real uRotX: 0.12 * Math.sin(splash.elapsedSec * 1.45)
        property real uFlash: Math.exp(-Math.pow((splash.elapsedSec - 2.68) * 5.0, 2.0)) * 0.92
        property real uUnit: (0.62 * splash.unitPx * 100.0) / Math.max(1.0, Math.min(width, height))
        property real uLight: Theme.dark ? 0.0 : 1.0
        property color uAccent: Theme.gold

        fragmentShader: "qrc:/qt/qml/AuroraPlayDesktop/resources/shaders/aurora_splash.frag.qsb"
    }

    // 4 Orbiting Frosted 3D-Perspective Chips merging into the Play Prism
    Repeater {
        model: [
            { label: "Movies",  icon: "grid",       accent: "#F6DF8A" },
            { label: "Series",  icon: "play",       accent: "#38BDF8" },
            { label: "Live TV", icon: "device",     accent: "#34D399" },
            { label: "Music",   icon: "music_note", accent: "#E6C35A" }
        ]
        delegate: Rectangle {
            readonly property real enterT: splash.easeOutCubic(splash.seg(splash.elapsedSec, 0.25 + index * 0.15, 1.08 + index * 0.15))
            readonly property real mergeT: splash.easeInOutCubic(splash.seg(splash.elapsedSec, 1.92, 2.74))
            readonly property real ang: index * Math.PI * 0.5 - 2.36 + (splash.elapsedSec - 0.85) * 0.60 + mergeT * 1.85
            readonly property real rad: splash.unitPx * (30.0 + (1.0 - enterT) * 44.0) * (1.0 - mergeT)
            readonly property real chipScale: 1.0 - 0.76 * mergeT

            width: Math.max(54, splash.unitPx * 20.5)
            height: Math.max(62, splash.unitPx * 23.0)
            radius: Math.max(14, splash.unitPx * 4.8)
            x: splash.width * 0.5 - width * 0.5 + Math.cos(ang) * rad
            y: splash.height * 0.41 - height * 0.5 + Math.sin(ang) * rad * 1.06
            opacity: enterT * (1.0 - splash.seg(splash.elapsedSec, 2.46, 2.74))

            color: Theme.dark ? Qt.rgba(0.11, 0.14, 0.20, 0.58) : Qt.rgba(1.0, 0.99, 0.96, 0.78)
            border.width: 1
            border.color: Theme.dark ? Qt.rgba(0.96, 0.87, 0.54, 0.44) : Qt.rgba(0.71, 0.54, 0.11, 0.40)

            transform: [
                Scale {
                    origin.x: width * 0.5
                    origin.y: height * 0.5
                    xScale: chipScale
                    yScale: chipScale
                },
                Rotation {
                    origin.x: width * 0.5
                    origin.y: height * 0.5
                    axis { x: 0; y: 1; z: 0 }
                    angle: -Math.cos(ang) * 26.0 + (1.0 - enterT) * 78.0
                },
                Rotation {
                    origin.x: width * 0.5
                    origin.y: height * 0.5
                    axis { x: 1; y: 0; z: 0 }
                    angle: Math.sin(ang) * 16.0
                }
            ]

            // Curved upper liquid-glass dome glare
            Rectangle {
                anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top
                anchors.margins: 1
                height: Math.round(parent.height * 0.45)
                topLeftRadius: Math.max(4, parent.radius - 1)
                topRightRadius: Math.max(4, parent.radius - 1)
                gradient: Gradient {
                    GradientStop { position: 0.0; color: Qt.rgba(1, 1, 1, Theme.dark ? 0.20 : 0.72) }
                    GradientStop { position: 1.0; color: "transparent" }
                }
            }

            Column {
                anchors.centerIn: parent
                spacing: Math.max(5, splash.unitPx * 1.8)

                AuroraIcon {
                    anchors.horizontalCenter: parent.horizontalCenter
                    name: modelData.icon
                    iconSize: Math.max(18, Math.round(splash.unitPx * 6.4))
                    color: Theme.dark ? modelData.accent : "#8A6410"
                }

                Text {
                    anchors.horizontalCenter: parent.horizontalCenter
                    text: modelData.label
                    font.family: Theme.fontSans
                    font.pixelSize: Math.max(10, Math.round(splash.unitPx * 3.0))
                    font.weight: Font.DemiBold
                    color: Theme.dark ? "#F8FAFC" : "#1D1708"
                }
            }
        }
    }

    // Center Brand Reveal: Flip-Up "AuroraPlay" + Ecosystem Subtitle + "Always ad-free" Pill
    Column {
        anchors.horizontalCenter: parent.horizontalCenter
        y: Math.round(splash.height * 0.625)
        spacing: Math.max(8, Math.round(splash.unitPx * 2.4))

        Row {
            anchors.horizontalCenter: parent.horizontalCenter
            spacing: 1

            Repeater {
                model: splash.titleChars
                delegate: Text {
                    readonly property real lt: splash.easeOutCubic(splash.seg(splash.elapsedSec, 3.18 + index * 0.055, 3.82 + index * 0.055))
                    readonly property bool isPlayPart: index >= 6
                    text: modelData
                    font.family: Theme.fontSans
                    font.pixelSize: Math.max(28, Math.round(splash.unitPx * 9.8))
                    font.weight: Font.Bold
                    color: isPlayPart ? (Theme.dark ? "#F6DF8A" : "#9A6E12") : (Theme.dark ? "#FFFFFF" : "#1D1708")
                    opacity: lt
                    transform: [
                        Translate { y: (1.0 - lt) * splash.unitPx * 6.5 },
                        Rotation {
                            origin.x: width * 0.5
                            origin.y: height * 0.5
                            axis { x: 1; y: 0; z: 0 }
                            angle: (1.0 - lt) * -78.0
                        }
                    ]
                }
            }
        }

        Text {
            readonly property real st: splash.easeOutCubic(splash.seg(splash.elapsedSec, 4.02, 4.58))
            anchors.horizontalCenter: parent.horizontalCenter
            text: "Movies  \u00b7  Series  \u00b7  Live TV  \u00b7  Music"
            font.family: Theme.fontSans
            font.pixelSize: Math.max(12, Math.round(splash.unitPx * 3.1))
            font.weight: Font.Medium
            color: Theme.dark ? Qt.rgba(0.85, 0.90, 0.96, 0.80) : "#6B5A30"
            opacity: st
            transform: Translate { y: (1.0 - st) * splash.unitPx * 3.5 }
        }

        Rectangle {
            readonly property real pt: splash.easeOutCubic(splash.seg(splash.elapsedSec, 4.30, 4.86))
            anchors.horizontalCenter: parent.horizontalCenter
            height: Math.max(26, Math.round(splash.unitPx * 6.6))
            width: pillLbl.implicitWidth + 30
            radius: height * 0.5
            opacity: pt
            transform: Translate { y: (1.0 - pt) * splash.unitPx * 3.5 }
            color: Theme.dark ? Qt.rgba(0.96, 0.87, 0.54, 0.14) : Qt.rgba(1.0, 0.98, 0.92, 0.82)
            border.width: 1
            border.color: Theme.dark ? Qt.rgba(0.96, 0.87, 0.54, 0.45) : Qt.rgba(0.66, 0.48, 0.09, 0.42)

            Text {
                id: pillLbl
                anchors.centerIn: parent
                text: "Always ad-free"
                font.family: Theme.fontSans
                font.pixelSize: Math.max(11, Math.round(splash.unitPx * 2.85))
                font.weight: Font.DemiBold
                color: Theme.dark ? "#F6DF8A" : "#8A6410"
            }
        }
    }

    // Minimal Bottom Progress Filament + Skip Cue
    Column {
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.bottom: parent.bottom
        anchors.bottomMargin: 24
        spacing: 9

        Rectangle {
            anchors.horizontalCenter: parent.horizontalCenter
            width: 196
            height: 2.5
            radius: 1.25
            color: Theme.dark ? Qt.rgba(1, 1, 1, 0.14) : Qt.rgba(0.11, 0.09, 0.03, 0.12)
            clip: true

            Rectangle {
                anchors.fill: parent
                radius: 1.25
                transform: Scale {
                    origin.x: 0
                    origin.y: 0
                    xScale: splash.clamp01(splash.elapsedSec / splash.durationSec)
                }
                gradient: Gradient {
                    orientation: Gradient.Horizontal
                    GradientStop { position: 0.0; color: "#38BDF8" }
                    GradientStop { position: 0.45; color: "#34D399" }
                    GradientStop { position: 1.0; color: "#F6DF8A" }
                }
            }
        }

        Text {
            anchors.horizontalCenter: parent.horizontalCenter
            text: "Click anywhere to skip"
            font.family: Theme.fontMono
            font.pixelSize: 10
            color: Theme.dark ? Qt.rgba(1, 1, 1, 0.36) : Qt.rgba(0.11, 0.09, 0.03, 0.38)
        }
    }

    // Monotonic VSync FrameAnimation stops immediately on skip / finish
    FrameAnimation {
        id: frameClock
        running: splash.visible && !splash.dismissing
        onTriggered: {
            splash.elapsedSec += Math.min(0.05, Math.max(0.001, frameTime));
            if (splash.elapsedSec >= splash.durationSec) {
                splash.dismissNow();
            }
        }
    }

    ParallelAnimation {
        id: fadeOutAnim
        NumberAnimation { target: splash; property: "opacity"; to: 0.0; duration: 300; easing.type: Easing.OutCubic }
        NumberAnimation { target: splash; property: "scale"; to: 1.025; duration: 300; easing.type: Easing.OutCubic }
        onFinished: {
            splash.visible = false;
            splash.finished();
        }
    }

    MouseArea {
        anchors.fill: parent
        onClicked: splash.dismissNow()
    }
}
