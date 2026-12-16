import QtQuick
import QtQuick.Layouts
import "../theme"

// Stage 2 Aurora Cinema Splash Reveal adapted from Android AuroraSplashOverlay.kt
Item {
    id: splash
    signal finished()

    anchors.fill: parent
    z: 200

    property bool dismissing: false
    property real orbitalAngle: 0
    property real ambientPulse: 0.90
    property real emblemScale: 0.78
    property real emblemOpacity: 0.0
    property real wordOpacity: 0.0
    property real wordOffsetY: 16
    property real wordSpacing: 3.8
    property real subtitleOpacity: 0.0
    property real loadProgress: 0.0

    function dismissNow() {
        if (dismissing) return;
        dismissing = true;
        fadeOutAnim.start();
    }

    opacity: 1.0
    scale: 1.0

    // Translucent Smoked / Ivory Cinema Backdrop
    Rectangle {
        anchors.fill: parent
        color: Theme.dark ? "#040509" : "#F3EFE6"
    }

    // Static one-shot Aurora curtain + radial halo Canvases (painted once, scaled via GPU transform - zero 60Hz Canvas repaints)
    Canvas {
        id: bgWaves
        anchors.fill: parent
        antialiasing: true
        onWidthChanged: requestPaint()
        onHeightChanged: requestPaint()
        onPaint: {
            var ctx = getContext("2d");
            ctx.clearRect(0, 0, width, height);

            // Aurora Curtain 1
            ctx.beginPath();
            ctx.moveTo(-width * 0.06, height * 0.39);
            ctx.bezierCurveTo(width * 0.28, height * 0.27, width * 0.58, height * 0.45, width * 1.06, height * 0.31);
            var g1 = ctx.createLinearGradient(0, 0, width, 0);
            g1.addColorStop(0.0, "rgba(56, 189, 248, 0.0)");
            g1.addColorStop(0.45, Theme.dark ? "rgba(56, 189, 248, 0.16)" : "rgba(56, 189, 248, 0.14)");
            g1.addColorStop(0.75, Theme.dark ? "rgba(52, 211, 153, 0.18)" : "rgba(52, 211, 153, 0.14)");
            g1.addColorStop(1.0, "rgba(0,0,0,0)");
            ctx.strokeStyle = g1;
            ctx.lineWidth = 42;
            ctx.lineCap = "round";
            ctx.stroke();

            // Aurora Curtain 2
            ctx.beginPath();
            ctx.moveTo(-width * 0.06, height * 0.46);
            ctx.bezierCurveTo(width * 0.34, height * 0.36, width * 0.64, height * 0.52, width * 1.06, height * 0.41);
            var g2 = ctx.createLinearGradient(0, 0, width, 0);
            g2.addColorStop(0.0, "rgba(212, 175, 55, 0.0)");
            g2.addColorStop(0.5, Theme.dark ? "rgba(246, 223, 138, 0.16)" : "rgba(212, 175, 55, 0.20)");
            g2.addColorStop(1.0, "rgba(0,0,0,0)");
            ctx.strokeStyle = g2;
            ctx.lineWidth = 26;
            ctx.stroke();
        }
    }

    Canvas {
        id: radialHalo
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.verticalCenter: parent.verticalCenter
        anchors.verticalCenterOffset: -Math.round(parent.height * 0.06)
        readonly property real haloDim: Math.min(760, Math.round(Math.min(parent.width, parent.height) * 0.92))
        width: haloDim
        height: haloDim
        scale: splash.ambientPulse
        onWidthChanged: requestPaint()
        Component.onCompleted: requestPaint()
        onPaint: {
            var ctx = getContext("2d");
            ctx.clearRect(0, 0, width, height);
            var cx = width * 0.5;
            var cy = height * 0.5;
            var r = width * 0.5;
            var gRad = ctx.createRadialGradient(cx, cy, 4, cx, cy, Math.max(20, r));
            gRad.addColorStop(0.0, Theme.dark ? "rgba(52, 211, 153, 0.18)" : "rgba(56, 189, 248, 0.16)");
            gRad.addColorStop(0.38, Theme.dark ? "rgba(56, 189, 248, 0.14)" : "rgba(212, 175, 55, 0.22)");
            gRad.addColorStop(0.70, Theme.dark ? "rgba(212, 175, 55, 0.08)" : "rgba(250, 227, 156, 0.08)");
            gRad.addColorStop(1.0, "rgba(0, 0, 0, 0.0)");
            ctx.fillStyle = gRad;
            ctx.fillRect(0, 0, width, height);
        }
    }

    NumberAnimation on ambientPulse {
        running: splash.visible && !splash.dismissing
        from: 0.92; to: 1.08; duration: 1800
        loops: Animation.Infinite
        easing.type: Easing.InOutSine
    }

    NumberAnimation on orbitalAngle {
        running: splash.visible && !splash.dismissing
        from: 0; to: 360; duration: 5400
        loops: Animation.Infinite
    }

    Column {
        anchors.centerIn: parent
        spacing: 18

        Item {
            width: 176
            height: 176
            anchors.horizontalCenter: parent.horizontalCenter

            // Rotating Orbital Telemetry Sweep Ring
            Canvas {
                anchors.fill: parent
                antialiasing: true
                rotation: splash.orbitalAngle
                opacity: splash.emblemOpacity
                onPaint: {
                    var ctx = getContext("2d");
                    ctx.clearRect(0, 0, width, height);
                    var pad = 8;
                    var cx = width * 0.5;
                    var cy = height * 0.5;
                    var rad = (Math.min(width, height) - pad * 2) * 0.5;
                    var gArc = ctx.createLinearGradient(0, 0, width, height);
                    gArc.addColorStop(0.0, "#38BDF8");
                    gArc.addColorStop(0.5, "#34D399");
                    gArc.addColorStop(1.0, "#F6DF8A");
                    ctx.beginPath();
                    ctx.arc(cx, cy, rad, -Math.PI * 0.6, Math.PI * 0.72, false);
                    ctx.strokeStyle = gArc;
                    ctx.lineWidth = 2.4;
                    ctx.lineCap = "round";
                    ctx.stroke();
                }
            }

            // Pure Liquid Glass Prism Box holding Aurora Ribbon Play Crest
            GlassPanel {
                anchors.centerIn: parent
                width: 124
                height: 124
                panelRadius: 34
                strong: true
                accentRim: true
                scale: splash.emblemScale
                opacity: splash.emblemOpacity

                AuroraCrest {
                    anchors.centerIn: parent
                    emblemSize: 94
                    animatedSheen: false
                }
            }
        }

        Column {
            anchors.horizontalCenter: parent.horizontalCenter
            spacing: 8
            opacity: splash.wordOpacity
            transform: Translate { y: splash.wordOffsetY }

            AuroraWordmark {
                anchors.horizontalCenter: parent.horizontalCenter
                fontSize: 28
                letterSpacing: splash.wordSpacing
            }

            Row {
                anchors.horizontalCenter: parent.horizontalCenter
                spacing: 10
                opacity: splash.subtitleOpacity

                Rectangle {
                    width: 26; height: 1
                    anchors.verticalCenter: parent.verticalCenter
                    gradient: Gradient {
                        orientation: Gradient.Horizontal
                        GradientStop { position: 0.0; color: "transparent" }
                        GradientStop { position: 1.0; color: "#34D399" }
                    }
                }

                Text {
                    text: "PRIVATE CINEMA"
                    font.family: Theme.fontMono
                    font.pixelSize: 11
                    font.weight: Font.Bold
                    font.letterSpacing: 3.4
                    color: Theme.goldBright
                }

                Rectangle {
                    width: 26; height: 1
                    anchors.verticalCenter: parent.verticalCenter
                    gradient: Gradient {
                        orientation: Gradient.Horizontal
                        GradientStop { position: 0.0; color: Theme.goldBright }
                        GradientStop { position: 1.0; color: "transparent" }
                    }
                }
            }
        }

        // Sleek Aurora-to-Gold loading filament
        Rectangle {
            anchors.horizontalCenter: parent.horizontalCenter
            width: 156
            height: 4
            radius: 2
            opacity: splash.wordOpacity
            color: Theme.dark ? Qt.rgba(1, 1, 1, 0.14) : Qt.rgba(0.06, 0.09, 0.16, 0.10)
            clip: true

            Rectangle {
                height: parent.height
                width: Math.round(parent.width * splash.loadProgress)
                radius: 2
                gradient: Gradient {
                    orientation: Gradient.Horizontal
                    GradientStop { position: 0.0; color: "#38BDF8" }
                    GradientStop { position: 0.35; color: "#34D399" }
                    GradientStop { position: 0.70; color: "#F6DF8A" }
                    GradientStop { position: 1.0; color: "#D4AF37" }
                }
            }
        }
    }

    ParallelAnimation {
        id: revealAnim
        running: true
        NumberAnimation { target: splash; property: "emblemOpacity"; to: 1.0; duration: 380; easing.type: Easing.OutCubic }
        NumberAnimation { target: splash; property: "emblemScale"; to: 1.0; duration: 540; easing.type: Easing.OutBack }
        SequentialAnimation {
            PauseAnimation { duration: 70 }
            ParallelAnimation {
                NumberAnimation { target: splash; property: "wordOpacity"; to: 1.0; duration: 300; easing.type: Easing.OutCubic }
                NumberAnimation { target: splash; property: "wordOffsetY"; to: 0; duration: 320; easing.type: Easing.OutCubic }
                NumberAnimation { target: splash; property: "wordSpacing"; to: 0.6; duration: 420; easing.type: Easing.OutCubic }
            }
        }
        SequentialAnimation {
            PauseAnimation { duration: 150 }
            NumberAnimation { target: splash; property: "subtitleOpacity"; to: 1.0; duration: 280; easing.type: Easing.OutCubic }
        }
        SequentialAnimation {
            PauseAnimation { duration: 100 }
            NumberAnimation { target: splash; property: "loadProgress"; to: 1.0; duration: 680; easing.type: Easing.InOutCubic }
        }
    }

    Timer {
        interval: 820
        running: true
        onTriggered: splash.dismissNow()
    }

    ParallelAnimation {
        id: fadeOutAnim
        NumberAnimation { target: splash; property: "opacity"; to: 0.0; duration: 240; easing.type: Easing.InOutCubic }
        NumberAnimation { target: splash; property: "scale"; to: 1.03; duration: 240; easing.type: Easing.InOutCubic }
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
