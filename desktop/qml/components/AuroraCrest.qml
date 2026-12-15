import QtQuick
import "../theme"

// Native vector Canvas matching Android AuroraVaultMiniCrest & home.html Ribbon Play Emblem
Item {
    id: crest
    property int emblemSize: 32
    property bool framed: false
    property bool animatedSheen: false
    property real sheenPos: -0.6

    width: emblemSize
    height: emblemSize

    Rectangle {
        anchors.fill: parent
        visible: crest.framed
        radius: Math.round(crest.width * 0.28)
        gradient: Gradient {
            GradientStop { position: 0.0; color: Theme.dark ? "#1B170E" : "#1E1A12" }
            GradientStop { position: 1.0; color: "#090A0E" }
        }
        border.width: 1
        border.color: Qt.rgba(0.96, 0.87, 0.54, 0.56)

        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.leftMargin: Math.round(parent.radius * 0.45)
            anchors.rightMargin: Math.round(parent.radius * 0.45)
            anchors.topMargin: 1
            height: 1
            color: Qt.rgba(1.0, 0.96, 0.82, 0.52)
        }
    }

    Canvas {
        id: cv
        anchors.fill: parent
        anchors.margins: crest.framed ? Math.round(crest.width * 0.12) : 0
        antialiasing: true
        onWidthChanged: requestPaint()
        onHeightChanged: requestPaint()

        onPaint: {
            var ctx = getContext("2d");
            ctx.clearRect(0, 0, width, height);
            var dim = Math.min(width, height);
            var s = dim / 108.0;
            var ox = (width - dim) * 0.5;
            var oy = (height - dim) * 0.5;

            // Top Aurora Ribbon (Cyan -> Emerald -> Champagne Gold)
            ctx.beginPath();
            ctx.moveTo(ox + 26 * s, oy + 28 * s);
            ctx.bezierCurveTo(ox + 44 * s, oy + 16 * s, ox + 66 * s, oy + 24 * s, ox + 85 * s, oy + 48 * s);
            ctx.bezierCurveTo(ox + 70 * s, oy + 40 * s, ox + 50 * s, oy + 35 * s, ox + 34 * s, oy + 42 * s);
            ctx.closePath();
            var gTop = ctx.createLinearGradient(ox + 18 * s, oy + 22 * s, ox + 88 * s, oy + 56 * s);
            gTop.addColorStop(0.0, "#38BDF8");
            gTop.addColorStop(0.52, "#34D399");
            gTop.addColorStop(1.0, "#F6DF8A");
            ctx.fillStyle = gTop;
            ctx.fill();

            // Center Metallic Gold Wing
            ctx.beginPath();
            ctx.moveTo(ox + 34 * s, oy + 31 * s);
            ctx.lineTo(ox + 84 * s, oy + 54 * s);
            ctx.lineTo(ox + 34 * s, oy + 77 * s);
            ctx.bezierCurveTo(ox + 39 * s, oy + 63 * s, ox + 39 * s, oy + 45 * s, ox + 34 * s, oy + 31 * s);
            ctx.closePath();
            var gMid = ctx.createLinearGradient(ox + 30 * s, oy + 30 * s, ox + 86 * s, oy + 62 * s);
            gMid.addColorStop(0.0, "#FFF7D6");
            gMid.addColorStop(0.55, "#E6C35A");
            gMid.addColorStop(1.0, "#D4AF37");
            ctx.fillStyle = gMid;
            ctx.fill();

            // Lower Deep Gold Ribbon
            ctx.beginPath();
            ctx.moveTo(ox + 26 * s, oy + 80 * s);
            ctx.bezierCurveTo(ox + 44 * s, oy + 92 * s, ox + 66 * s, oy + 84 * s, ox + 85 * s, oy + 60 * s);
            ctx.bezierCurveTo(ox + 70 * s, oy + 68 * s, ox + 50 * s, oy + 73 * s, ox + 34 * s, oy + 66 * s);
            ctx.closePath();
            var gLow = ctx.createLinearGradient(ox + 24 * s, oy + 62 * s, ox + 84 * s, oy + 86 * s);
            gLow.addColorStop(0.0, "#D4AF37");
            gLow.addColorStop(1.0, "#825D0D");
            ctx.fillStyle = gLow;
            ctx.fill();

            // Dark inner core triangle
            ctx.beginPath();
            ctx.moveTo(ox + 39 * s, oy + 42 * s);
            ctx.lineTo(ox + 67 * s, oy + 54 * s);
            ctx.lineTo(ox + 39 * s, oy + 66 * s);
            ctx.closePath();
            ctx.fillStyle = "#0A0B10";
            ctx.fill();

            // Crisp white specular edge
            ctx.beginPath();
            ctx.moveTo(ox + 34 * s, oy + 31 * s);
            ctx.lineTo(ox + 84 * s, oy + 54 * s);
            ctx.lineTo(ox + 79 * s, oy + 54 * s);
            ctx.lineTo(ox + 34.8 * s, oy + 33.5 * s);
            ctx.closePath();
            ctx.fillStyle = "rgba(255,255,255,0.28)";
            ctx.fill();

            if (crest.animatedSheen && crest.sheenPos > -0.55 && crest.sheenPos < 1.55) {
                var sx = width * crest.sheenPos;
                var sw = width * 0.38;
                var gSheen = ctx.createLinearGradient(sx, 0, sx + sw, height * 0.85);
                gSheen.addColorStop(0.0, "rgba(255,255,255,0.0)");
                gSheen.addColorStop(0.5, "rgba(255,255,255,0.34)");
                gSheen.addColorStop(1.0, "rgba(255,255,255,0.0)");
                ctx.fillStyle = gSheen;
                ctx.fillRect(0, 0, width, height);
            }
        }
    }

    onSheenPosChanged: if (crest.animatedSheen && crest.visible) cv.requestPaint()

    SequentialAnimation on sheenPos {
        running: crest.animatedSheen && crest.visible
        loops: Animation.Infinite
        PauseAnimation { duration: 2400 }
        NumberAnimation { from: -0.6; to: 1.6; duration: 920; easing.type: Easing.InOutCubic }
        PauseAnimation { duration: 2800 }
    }
}
