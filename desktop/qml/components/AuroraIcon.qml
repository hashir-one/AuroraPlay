import QtQuick
import "../theme"

Item {
    id: root
    property string name: ""
    property real iconSize: 16
    property color color: Theme.text
    property bool filled: false
    property real strokeWidth: 1.85

    implicitWidth: iconSize
    implicitHeight: iconSize
    width: iconSize
    height: iconSize

    onNameChanged: cv.requestPaint()
    onColorChanged: cv.requestPaint()
    onFilledChanged: cv.requestPaint()
    onIconSizeChanged: cv.requestPaint()
    onStrokeWidthChanged: cv.requestPaint()
    onVisibleChanged: if (visible) cv.requestPaint()

    Canvas {
        id: cv
        anchors.fill: parent
        antialiasing: true
        Component.onCompleted: requestPaint()
        onWidthChanged: requestPaint()
        onHeightChanged: requestPaint()

        onPaint: {
            var ctx = getContext("2d");
            ctx.save();
            ctx.clearRect(0, 0, width, height);
            var w = width;
            var h = height;
            if (w <= 0 || h <= 0) {
                ctx.restore();
                return;
            }
            ctx.scale(w / 24.0, h / 24.0);
            var col = String(root.color);
            ctx.strokeStyle = col;
            ctx.fillStyle = col;
            ctx.lineWidth = root.strokeWidth;
            ctx.lineCap = "round";
            ctx.lineJoin = "round";

            var n = root.name;

            if (n === "play") {
                ctx.beginPath();
                ctx.moveTo(6.5, 4.2);
                ctx.lineTo(19.5, 12.0);
                ctx.lineTo(6.5, 19.8);
                ctx.closePath();
                ctx.fill();
            } else if (n === "pause") {
                ctx.beginPath();
                ctx.roundedRect(6.0, 4.5, 4.2, 15.0, 1.5, 1.5);
                ctx.roundedRect(13.8, 4.5, 4.2, 15.0, 1.5, 1.5);
                ctx.fill();
            } else if (n === "next") {
                ctx.beginPath();
                ctx.moveTo(4.5, 5.2);
                ctx.lineTo(14.5, 12.0);
                ctx.lineTo(4.5, 18.8);
                ctx.closePath();
                ctx.fill();
                ctx.beginPath();
                ctx.roundedRect(17.2, 5.2, 2.5, 13.6, 1.1, 1.1);
                ctx.fill();
            } else if (n === "prev") {
                ctx.beginPath();
                ctx.roundedRect(4.3, 5.2, 2.5, 13.6, 1.1, 1.1);
                ctx.fill();
                ctx.beginPath();
                ctx.moveTo(19.5, 5.2);
                ctx.lineTo(9.5, 12.0);
                ctx.lineTo(19.5, 18.8);
                ctx.closePath();
                ctx.fill();
            } else if (n === "shuffle") {
                ctx.beginPath();
                ctx.moveTo(3, 6.8); ctx.lineTo(7.8, 6.8); ctx.lineTo(15.2, 17.2); ctx.lineTo(20.5, 17.2);
                ctx.moveTo(3, 17.2); ctx.lineTo(7.8, 17.2); ctx.lineTo(15.2, 6.8); ctx.lineTo(20.5, 6.8);
                ctx.moveTo(17.6, 4.2); ctx.lineTo(20.8, 6.8); ctx.lineTo(17.6, 9.4);
                ctx.moveTo(17.6, 14.6); ctx.lineTo(20.8, 17.2); ctx.lineTo(17.6, 19.8);
                ctx.stroke();
            } else if (n === "repeat" || n === "repeat_one") {
                ctx.beginPath();
                ctx.moveTo(17, 3.2); ctx.lineTo(20.4, 6.5); ctx.lineTo(17, 9.8);
                ctx.moveTo(4, 11.5); ctx.lineTo(4, 9.2);
                ctx.quadraticCurveTo(4, 6.5, 6.8, 6.5);
                ctx.lineTo(20.0, 6.5);
                ctx.moveTo(7, 20.8); ctx.lineTo(3.6, 17.5); ctx.lineTo(7, 14.2);
                ctx.moveTo(20, 12.5); ctx.lineTo(20, 14.8);
                ctx.quadraticCurveTo(20, 17.5, 17.2, 17.5);
                ctx.lineTo(4.0, 17.5);
                ctx.stroke();
                if (n === "repeat_one") {
                    ctx.beginPath();
                    ctx.moveTo(11.0, 10.2); ctx.lineTo(12.4, 9.0); ctx.lineTo(12.4, 15.0);
                    ctx.stroke();
                }
            } else if (n === "music_note") {
                ctx.beginPath();
                ctx.arc(7.0, 17.8, 2.9, 0, Math.PI * 2);
                ctx.fill();
                ctx.beginPath();
                ctx.arc(17.2, 15.4, 2.9, 0, Math.PI * 2);
                ctx.fill();
                ctx.beginPath();
                ctx.moveTo(9.4, 17.5);
                ctx.lineTo(9.4, 5.8);
                ctx.lineTo(19.6, 3.8);
                ctx.lineTo(19.6, 15.1);
                ctx.moveTo(9.4, 9.5);
                ctx.lineTo(19.6, 7.5);
                ctx.stroke();
            } else if (n === "radio") {
                ctx.beginPath();
                ctx.arc(12, 12, 2.3, 0, Math.PI * 2);
                ctx.fill();
                ctx.beginPath();
                ctx.arc(12, 12, 5.8, -0.82, 0.82);
                ctx.stroke();
                ctx.beginPath();
                ctx.arc(12, 12, 5.8, Math.PI - 0.82, Math.PI + 0.82);
                ctx.stroke();
                ctx.beginPath();
                ctx.arc(12, 12, 9.2, -0.78, 0.78);
                ctx.stroke();
                ctx.beginPath();
                ctx.arc(12, 12, 9.2, Math.PI - 0.78, Math.PI + 0.78);
                ctx.stroke();
            } else if (n === "waveform" || n === "deep_bass") {
                ctx.beginPath();
                ctx.moveTo(3.5, 10); ctx.lineTo(3.5, 14);
                ctx.moveTo(7.7, 6.5); ctx.lineTo(7.7, 17.5);
                ctx.moveTo(12.0, 3.8); ctx.lineTo(12.0, 20.2);
                ctx.moveTo(16.3, 7.2); ctx.lineTo(16.3, 16.8);
                ctx.moveTo(20.5, 9.5); ctx.lineTo(20.5, 14.5);
                ctx.stroke();
            } else if (n === "sliders") {
                ctx.beginPath();
                ctx.moveTo(6, 4); ctx.lineTo(6, 20);
                ctx.moveTo(12, 4); ctx.lineTo(12, 20);
                ctx.moveTo(18, 4); ctx.lineTo(18, 20);
                ctx.stroke();
                ctx.beginPath();
                ctx.arc(6, 9, 2.2, 0, Math.PI * 2);
                ctx.arc(12, 15, 2.2, 0, Math.PI * 2);
                ctx.arc(18, 8, 2.2, 0, Math.PI * 2);
                ctx.fill();
            } else if (n === "queue") {
                ctx.beginPath();
                ctx.moveTo(4, 6.5); ctx.lineTo(15, 6.5);
                ctx.moveTo(4, 12.0); ctx.lineTo(20, 12.0);
                ctx.moveTo(4, 17.5); ctx.lineTo(13, 17.5);
                ctx.stroke();
                ctx.beginPath();
                ctx.moveTo(16.5, 15.2); ctx.lineTo(20.8, 17.6); ctx.lineTo(16.5, 20.0);
                ctx.closePath();
                ctx.fill();
            } else if (n === "lyrics") {
                ctx.beginPath();
                ctx.moveTo(4, 6); ctx.lineTo(20, 6);
                ctx.moveTo(4, 11); ctx.lineTo(16.5, 11);
                ctx.moveTo(4, 16); ctx.lineTo(19, 16);
                ctx.moveTo(4, 20.2); ctx.lineTo(11, 20.2);
                ctx.stroke();
            } else if (n === "volume" || n === "volume_mute") {
                ctx.beginPath();
                ctx.moveTo(3.2, 9.2);
                ctx.lineTo(7.4, 9.2);
                ctx.lineTo(12.2, 5.2);
                ctx.lineTo(12.2, 18.8);
                ctx.lineTo(7.4, 14.8);
                ctx.lineTo(3.2, 14.8);
                ctx.closePath();
                ctx.fill();
                if (n === "volume") {
                    ctx.beginPath();
                    ctx.arc(12.8, 12.0, 4.2, -0.78, 0.78);
                    ctx.stroke();
                    ctx.beginPath();
                    ctx.arc(12.8, 12.0, 7.6, -0.76, 0.76);
                    ctx.stroke();
                } else {
                    ctx.beginPath();
                    ctx.moveTo(16.0, 8.8); ctx.lineTo(21.2, 15.2);
                    ctx.moveTo(21.2, 8.8); ctx.lineTo(16.0, 15.2);
                    ctx.stroke();
                }
            } else if (n === "search") {
                ctx.beginPath();
                ctx.arc(10.5, 10.5, 6.2, 0, Math.PI * 2);
                ctx.stroke();
                ctx.beginPath();
                ctx.moveTo(15.0, 15.0);
                ctx.lineTo(20.4, 20.4);
                ctx.stroke();
            } else if (n === "download") {
                ctx.beginPath();
                ctx.moveTo(12, 4.0); ctx.lineTo(12, 15.2);
                ctx.moveTo(7.5, 11.2); ctx.lineTo(12, 15.8); ctx.lineTo(16.5, 11.2);
                ctx.moveTo(4.8, 19.5); ctx.lineTo(19.2, 19.5);
                ctx.stroke();
            } else if (n === "check") {
                ctx.beginPath();
                ctx.moveTo(4.8, 12.4);
                ctx.lineTo(9.8, 17.4);
                ctx.lineTo(19.4, 6.8);
                ctx.stroke();
            } else if (n === "close") {
                ctx.beginPath();
                ctx.moveTo(6.2, 6.2); ctx.lineTo(17.8, 17.8);
                ctx.moveTo(17.8, 6.2); ctx.lineTo(6.2, 17.8);
                ctx.stroke();
            } else if (n === "plus") {
                ctx.beginPath();
                ctx.moveTo(12, 5.2); ctx.lineTo(12, 18.8);
                ctx.moveTo(5.2, 12); ctx.lineTo(18.8, 12);
                ctx.stroke();
            } else if (n === "more") {
                ctx.beginPath(); ctx.arc(6.0, 12, 1.8, 0, Math.PI * 2); ctx.fill();
                ctx.beginPath(); ctx.arc(12.0, 12, 1.8, 0, Math.PI * 2); ctx.fill();
                ctx.beginPath(); ctx.arc(18.0, 12, 1.8, 0, Math.PI * 2); ctx.fill();
            } else if (n === "refresh") {
                ctx.beginPath();
                ctx.arc(12, 12, 7.2, -0.45, Math.PI * 1.45);
                ctx.stroke();
                ctx.beginPath();
                ctx.moveTo(16.2, 4.5);
                ctx.lineTo(19.8, 7.6);
                ctx.lineTo(15.6, 9.6);
                ctx.stroke();
            } else if (n === "arrow_left") {
                ctx.beginPath();
                ctx.moveTo(19.2, 12); ctx.lineTo(5.2, 12);
                ctx.moveTo(10.6, 6.6); ctx.lineTo(5.0, 12); ctx.lineTo(10.6, 17.4);
                ctx.stroke();
            } else if (n === "arrow_right") {
                ctx.beginPath();
                ctx.moveTo(4.8, 12); ctx.lineTo(18.8, 12);
                ctx.moveTo(13.4, 6.6); ctx.lineTo(19.0, 12); ctx.lineTo(13.4, 17.4);
                ctx.stroke();
            } else if (n === "arrow_up") {
                ctx.beginPath();
                ctx.moveTo(12, 19.2); ctx.lineTo(12, 5.2);
                ctx.moveTo(6.6, 10.6); ctx.lineTo(12, 5.0); ctx.lineTo(17.4, 10.6);
                ctx.stroke();
            } else if (n === "chevron_left") {
                ctx.beginPath();
                ctx.moveTo(15.2, 5.5); ctx.lineTo(8.5, 12); ctx.lineTo(15.2, 18.5);
                ctx.stroke();
            } else if (n === "chevron_right") {
                ctx.beginPath();
                ctx.moveTo(8.8, 5.5); ctx.lineTo(15.5, 12); ctx.lineTo(8.8, 18.5);
                ctx.stroke();
            } else if (n === "chevron_up") {
                ctx.beginPath();
                ctx.moveTo(5.5, 15.2); ctx.lineTo(12, 8.5); ctx.lineTo(18.5, 15.2);
                ctx.stroke();
            } else if (n === "chevron_down") {
                ctx.beginPath();
                ctx.moveTo(5.5, 8.8); ctx.lineTo(12, 15.5); ctx.lineTo(18.5, 8.8);
                ctx.stroke();
            } else if (n === "heart") {
                ctx.beginPath();
                ctx.moveTo(12.0, 20.0);
                ctx.bezierCurveTo(12.0, 20.0, 3.6, 14.5, 3.6, 8.6);
                ctx.bezierCurveTo(3.6, 5.3, 6.2, 3.8, 8.8, 3.8);
                ctx.bezierCurveTo(10.5, 3.8, 11.6, 4.8, 12.0, 6.0);
                ctx.bezierCurveTo(12.4, 4.8, 13.5, 3.8, 15.2, 3.8);
                ctx.bezierCurveTo(17.8, 3.8, 20.4, 5.3, 20.4, 8.6);
                ctx.bezierCurveTo(20.4, 14.5, 12.0, 20.0, 12.0, 20.0);
                ctx.closePath();
                if (root.filled) ctx.fill();
                ctx.stroke();
            } else if (n === "star") {
                ctx.beginPath();
                for (var s = 0; s < 10; s++) {
                    var ang = -Math.PI / 2 + s * (Math.PI / 5);
                    var rad = (s % 2 === 0) ? 9.2 : 4.2;
                    var sx = 12 + Math.cos(ang) * rad;
                    var sy = 12.4 + Math.sin(ang) * rad;
                    if (s === 0) ctx.moveTo(sx, sy);
                    else ctx.lineTo(sx, sy);
                }
                ctx.closePath();
                if (root.filled) ctx.fill();
                ctx.stroke();
            } else if (n === "sparkles") {
                // Primary 4-point star
                ctx.beginPath();
                ctx.moveTo(10.5, 2.5);
                ctx.quadraticCurveTo(10.5, 9.5, 17.5, 9.5);
                ctx.quadraticCurveTo(10.5, 9.5, 10.5, 16.5);
                ctx.quadraticCurveTo(10.5, 9.5, 3.5, 9.5);
                ctx.quadraticCurveTo(10.5, 9.5, 10.5, 2.5);
                ctx.closePath();
                ctx.fill();
                // Accent secondary sparkle
                ctx.beginPath();
                ctx.moveTo(18.0, 14.0);
                ctx.quadraticCurveTo(18.0, 17.5, 21.5, 17.5);
                ctx.quadraticCurveTo(18.0, 17.5, 18.0, 21.0);
                ctx.quadraticCurveTo(18.0, 17.5, 14.5, 17.5);
                ctx.quadraticCurveTo(18.0, 17.5, 18.0, 14.0);
                ctx.closePath();
                ctx.fill();
            } else if (n === "sun") {
                ctx.beginPath();
                ctx.arc(12, 12, 4.2, 0, Math.PI * 2);
                if (root.filled) ctx.fill();
                ctx.stroke();
                for (var r = 0; r < 8; r++) {
                    var a = r * (Math.PI / 4);
                    ctx.beginPath();
                    ctx.moveTo(12 + Math.cos(a) * 6.8, 12 + Math.sin(a) * 6.8);
                    ctx.lineTo(12 + Math.cos(a) * 9.5, 12 + Math.sin(a) * 9.5);
                    ctx.stroke();
                }
            } else if (n === "moon") {
                ctx.beginPath();
                ctx.arc(12.2, 12.2, 7.6, 0.35 * Math.PI, 1.82 * Math.PI, false);
                ctx.quadraticCurveTo(12.8, 12.2, 12.2 + Math.cos(0.35 * Math.PI) * 7.6, 12.2 + Math.sin(0.35 * Math.PI) * 7.6);
                ctx.closePath();
                if (root.filled) ctx.fill();
                ctx.stroke();
            } else if (n === "fullscreen") {
                ctx.beginPath();
                ctx.moveTo(4.5, 9.2); ctx.lineTo(4.5, 4.5); ctx.lineTo(9.2, 4.5);
                ctx.moveTo(14.8, 4.5); ctx.lineTo(19.5, 4.5); ctx.lineTo(19.5, 9.2);
                ctx.moveTo(19.5, 14.8); ctx.lineTo(19.5, 19.5); ctx.lineTo(14.8, 19.5);
                ctx.moveTo(9.2, 19.5); ctx.lineTo(4.5, 19.5); ctx.lineTo(4.5, 14.8);
                ctx.stroke();
            } else if (n === "fullscreen_exit") {
                ctx.beginPath();
                ctx.moveTo(9.2, 4.5); ctx.lineTo(9.2, 9.2); ctx.lineTo(4.5, 9.2);
                ctx.moveTo(14.8, 4.5); ctx.lineTo(14.8, 9.2); ctx.lineTo(19.5, 9.2);
                ctx.moveTo(19.5, 14.8); ctx.lineTo(14.8, 14.8); ctx.lineTo(14.8, 19.5);
                ctx.moveTo(4.5, 14.8); ctx.lineTo(9.2, 14.8); ctx.lineTo(9.2, 19.5);
                ctx.stroke();
            } else if (n === "panel_open" || n === "panel_close") {
                ctx.beginPath();
                ctx.roundedRect(3.8, 4.5, 16.4, 15.0, 2.5, 2.5);
                ctx.moveTo(14.5, 4.5); ctx.lineTo(14.5, 19.5);
                if (n === "panel_open") {
                    ctx.moveTo(10.8, 9.2); ctx.lineTo(7.8, 12.0); ctx.lineTo(10.8, 14.8);
                } else {
                    ctx.moveTo(7.8, 9.2); ctx.lineTo(10.8, 12.0); ctx.lineTo(7.8, 14.8);
                }
                ctx.stroke();
            } else if (n === "win_min") {
                ctx.beginPath();
                ctx.moveTo(6.0, 12.0); ctx.lineTo(18.0, 12.0);
                ctx.stroke();
            } else if (n === "win_max") {
                ctx.beginPath();
                ctx.roundedRect(6.2, 6.2, 11.6, 11.6, 1.5, 1.5);
                ctx.stroke();
            } else if (n === "win_restore") {
                ctx.beginPath();
                ctx.roundedRect(5.5, 8.2, 10.2, 10.2, 1.4, 1.4);
                ctx.moveTo(8.5, 8.2); ctx.lineTo(8.5, 5.8); ctx.lineTo(18.5, 5.8); ctx.lineTo(18.5, 15.6); ctx.lineTo(15.7, 15.6);
                ctx.stroke();
            } else if (n === "smile") {
                ctx.beginPath();
                ctx.arc(12, 12, 8.2, 0, Math.PI * 2);
                ctx.stroke();
                ctx.beginPath(); ctx.arc(9.2, 10.0, 1.1, 0, Math.PI * 2); ctx.fill();
                ctx.beginPath(); ctx.arc(14.8, 10.0, 1.1, 0, Math.PI * 2); ctx.fill();
                ctx.beginPath();
                ctx.arc(12, 12.2, 4.4, 0.2 * Math.PI, 0.8 * Math.PI);
                ctx.stroke();
            } else if (n === "bolt") {
                ctx.beginPath();
                ctx.moveTo(13.2, 3.2);
                ctx.lineTo(5.8, 13.0);
                ctx.lineTo(11.6, 13.0);
                ctx.lineTo(10.6, 20.8);
                ctx.lineTo(18.2, 11.0);
                ctx.lineTo(12.4, 11.0);
                ctx.closePath();
                ctx.fill();
            } else if (n === "wave") {
                ctx.beginPath();
                ctx.moveTo(3.5, 10.0);
                ctx.quadraticCurveTo(6.5, 6.2, 9.5, 10.0);
                ctx.quadraticCurveTo(12.5, 13.8, 15.5, 10.0);
                ctx.quadraticCurveTo(18.0, 7.0, 20.5, 10.0);
                ctx.moveTo(3.5, 15.2);
                ctx.quadraticCurveTo(6.5, 11.4, 9.5, 15.2);
                ctx.quadraticCurveTo(12.5, 19.0, 15.5, 15.2);
                ctx.quadraticCurveTo(18.0, 12.2, 20.5, 15.2);
                ctx.stroke();
            } else if (n === "diamond") {
                ctx.beginPath();
                ctx.moveTo(12, 3.8);
                ctx.lineTo(20.2, 12);
                ctx.lineTo(12, 20.2);
                ctx.lineTo(3.8, 12);
                ctx.closePath();
                if (root.filled) ctx.fill();
                ctx.stroke();
            } else if (n === "crown") {
                ctx.beginPath();
                ctx.moveTo(4.2, 17.5);
                ctx.lineTo(5.2, 7.8);
                ctx.lineTo(9.4, 12.0);
                ctx.lineTo(12.0, 6.2);
                ctx.lineTo(14.6, 12.0);
                ctx.lineTo(18.8, 7.8);
                ctx.lineTo(19.8, 17.5);
                ctx.closePath();
                if (root.filled) ctx.fill();
                ctx.stroke();
            } else if (n === "dot") {
                ctx.beginPath();
                ctx.arc(12, 12, 4.5, 0, Math.PI * 2);
                ctx.fill();
            } else if (n === "device") {
                ctx.beginPath();
                ctx.roundedRect(3.2, 5.2, 13.0, 9.5, 1.8, 1.8);
                ctx.moveTo(7.2, 18.0);
                ctx.lineTo(12.2, 18.0);
                ctx.moveTo(9.7, 14.7);
                ctx.lineTo(9.7, 18.0);
                ctx.roundedRect(15.2, 10.2, 5.6, 8.8, 1.2, 1.2);
                ctx.stroke();
            } else if (n === "users") {
                ctx.beginPath();
                ctx.arc(9.2, 8.2, 3.1, 0, Math.PI * 2);
                ctx.moveTo(3.5, 19.0);
                ctx.quadraticCurveTo(3.5, 14.4, 9.2, 14.4);
                ctx.quadraticCurveTo(14.9, 14.4, 14.9, 19.0);
                ctx.moveTo(16.0, 6.4);
                ctx.arc(16.0, 8.8, 2.4, -Math.PI / 2, Math.PI * 1.5);
                ctx.moveTo(16.5, 14.6);
                ctx.quadraticCurveTo(20.5, 14.8, 20.5, 19.0);
                ctx.stroke();
            } else if (n === "pip") {
                ctx.beginPath();
                ctx.roundedRect(3.2, 4.8, 17.6, 14.4, 2.2, 2.2);
                ctx.stroke();
                ctx.beginPath();
                ctx.roundedRect(11.4, 11.4, 7.2, 5.4, 1.2, 1.2);
                ctx.fill();
            } else if (n === "filter") {
                ctx.beginPath();
                ctx.moveTo(4.0, 6.5); ctx.lineTo(20.0, 6.5);
                ctx.moveTo(7.2, 12.0); ctx.lineTo(16.8, 12.0);
                ctx.moveTo(10.2, 17.5); ctx.lineTo(13.8, 17.5);
                ctx.stroke();
            } else if (n === "keyboard") {
                ctx.beginPath();
                ctx.roundedRect(2.8, 6.0, 18.4, 12.0, 2.2, 2.2);
                ctx.moveTo(6.6, 10.2); ctx.lineTo(7.4, 10.2);
                ctx.moveTo(10.2, 10.2); ctx.lineTo(11.0, 10.2);
                ctx.moveTo(13.8, 10.2); ctx.lineTo(14.6, 10.2);
                ctx.moveTo(17.0, 10.2); ctx.lineTo(17.8, 10.2);
                ctx.moveTo(8.0, 14.2); ctx.lineTo(16.0, 14.2);
                ctx.stroke();
            } else if (n === "activity") {
                ctx.beginPath();
                ctx.moveTo(3.0, 12.2);
                ctx.lineTo(7.2, 12.2);
                ctx.lineTo(10.0, 5.2);
                ctx.lineTo(14.0, 18.8);
                ctx.lineTo(16.8, 12.2);
                ctx.lineTo(21.0, 12.2);
                ctx.stroke();
            } else if (n === "settings") {
                ctx.beginPath();
                ctx.arc(12, 12, 3.2, 0, Math.PI * 2);
                ctx.stroke();
                for (var g = 0; g < 6; ++g) {
                    var ang = (g * Math.PI) / 3.0;
                    ctx.beginPath();
                    ctx.moveTo(12 + Math.cos(ang) * 5.6, 12 + Math.sin(ang) * 5.6);
                    ctx.lineTo(12 + Math.cos(ang) * 8.4, 12 + Math.sin(ang) * 8.4);
                    ctx.stroke();
                }
            } else if (n === "grid") {
                ctx.beginPath();
                ctx.roundedRect(4.0, 4.0, 6.4, 6.4, 1.4, 1.4);
                ctx.roundedRect(13.6, 4.0, 6.4, 6.4, 1.4, 1.4);
                ctx.roundedRect(4.0, 13.6, 6.4, 6.4, 1.4, 1.4);
                ctx.roundedRect(13.6, 13.6, 6.4, 6.4, 1.4, 1.4);
                ctx.stroke();
            } else if (n === "list") {
                ctx.beginPath();
                ctx.moveTo(4.5, 6.8); ctx.lineTo(19.5, 6.8);
                ctx.moveTo(4.5, 12.0); ctx.lineTo(19.5, 12.0);
                ctx.moveTo(4.5, 17.2); ctx.lineTo(19.5, 17.2);
                ctx.stroke();
            } else if (n === "lock") {
                ctx.beginPath();
                ctx.roundedRect(5.2, 10.6, 13.6, 9.4, 2.2, 2.2);
                ctx.moveTo(8.2, 10.6);
                ctx.lineTo(8.2, 7.8);
                ctx.arc(12.0, 7.8, 3.8, Math.PI, 0, false);
                ctx.lineTo(15.8, 10.6);
                ctx.stroke();
            } else if (n === "audio_bars") {
                ctx.beginPath();
                ctx.moveTo(4.5, 10.0); ctx.lineTo(4.5, 14.0);
                ctx.moveTo(8.2, 7.2); ctx.lineTo(8.2, 16.8);
                ctx.moveTo(12.0, 4.4); ctx.lineTo(12.0, 19.6);
                ctx.moveTo(15.8, 7.2); ctx.lineTo(15.8, 16.8);
                ctx.moveTo(19.5, 10.0); ctx.lineTo(19.5, 14.0);
                ctx.stroke();
            } else if (n === "subtitles") {
                ctx.beginPath();
                ctx.roundedRect(3.2, 5.2, 17.6, 13.6, 2.2, 2.2);
                ctx.moveTo(6.8, 12.6); ctx.lineTo(10.8, 12.6);
                ctx.moveTo(13.2, 12.6); ctx.lineTo(17.2, 12.6);
                ctx.moveTo(6.8, 15.8); ctx.lineTo(17.2, 15.8);
                ctx.stroke();
            } else if (n === "link") {
                ctx.beginPath();
                ctx.moveTo(10.0, 13.0);
                ctx.bezierCurveTo(11.6, 14.6, 14.2, 14.6, 15.8, 13.0);
                ctx.lineTo(18.6, 10.2);
                ctx.bezierCurveTo(20.2, 8.6, 20.2, 6.0, 18.6, 4.4);
                ctx.bezierCurveTo(17.0, 2.8, 14.4, 2.8, 12.8, 4.4);
                ctx.lineTo(11.4, 5.8);
                ctx.stroke();
                ctx.beginPath();
                ctx.moveTo(14.0, 11.0);
                ctx.bezierCurveTo(12.4, 9.4, 9.8, 9.4, 8.2, 11.0);
                ctx.lineTo(5.4, 13.8);
                ctx.bezierCurveTo(3.8, 15.4, 3.8, 18.0, 5.4, 19.6);
                ctx.bezierCurveTo(7.0, 21.2, 9.6, 21.2, 11.2, 19.6);
                ctx.lineTo(12.6, 18.2);
                ctx.stroke();
            } else if (n === "folder") {
                ctx.beginPath();
                ctx.moveTo(3.2, 7.2);
                ctx.quadraticCurveTo(3.2, 5.2, 5.2, 5.2);
                ctx.lineTo(9.4, 5.2);
                ctx.lineTo(11.6, 7.8);
                ctx.lineTo(18.8, 7.8);
                ctx.quadraticCurveTo(20.8, 7.8, 20.8, 9.8);
                ctx.lineTo(20.8, 17.2);
                ctx.quadraticCurveTo(20.8, 19.2, 18.8, 19.2);
                ctx.lineTo(5.2, 19.2);
                ctx.quadraticCurveTo(3.2, 19.2, 3.2, 17.2);
                ctx.closePath();
                ctx.stroke();
            } else if (n === "usb") {
                ctx.beginPath();
                ctx.roundedRect(6.5, 9.0, 11.0, 11.2, 2.2, 2.2);
                ctx.moveTo(9.0, 9.0); ctx.lineTo(9.0, 4.2); ctx.lineTo(15.0, 4.2); ctx.lineTo(15.0, 9.0);
                ctx.stroke();
                ctx.beginPath();
                ctx.arc(10.6, 6.8, 0.9, 0, Math.PI * 2);
                ctx.arc(13.4, 6.8, 0.9, 0, Math.PI * 2);
                ctx.fill();
            } else if (n === "copy") {
                ctx.beginPath();
                ctx.roundedRect(9.2, 9.2, 10.6, 10.6, 2.0, 2.0);
                ctx.moveTo(14.8, 9.2);
                ctx.lineTo(14.8, 6.2);
                ctx.quadraticCurveTo(14.8, 4.4, 13.0, 4.4);
                ctx.lineTo(6.2, 4.4);
                ctx.quadraticCurveTo(4.4, 4.4, 4.4, 6.2);
                ctx.lineTo(4.4, 13.0);
                ctx.quadraticCurveTo(4.4, 14.8, 6.2, 14.8);
                ctx.lineTo(9.2, 14.8);
                ctx.stroke();
            } else if (n === "swap") {
                ctx.beginPath();
                ctx.moveTo(4.5, 8.2); ctx.lineTo(19.5, 8.2);
                ctx.moveTo(15.8, 4.6); ctx.lineTo(19.5, 8.2); ctx.lineTo(15.8, 11.8);
                ctx.moveTo(19.5, 15.8); ctx.lineTo(4.5, 15.8);
                ctx.moveTo(8.2, 12.2); ctx.lineTo(4.5, 15.8); ctx.lineTo(8.2, 19.4);
                ctx.stroke();
            } else if (n === "trash") {
                ctx.beginPath();
                ctx.moveTo(4.2, 6.5); ctx.lineTo(19.8, 6.5);
                ctx.moveTo(9.0, 6.5); ctx.lineTo(9.8, 4.0); ctx.lineTo(14.2, 4.0); ctx.lineTo(15.0, 6.5);
                ctx.moveTo(6.5, 6.5); ctx.lineTo(7.4, 19.2); ctx.quadraticCurveTo(7.5, 20.4, 8.8, 20.4);
                ctx.lineTo(15.2, 20.4); ctx.quadraticCurveTo(16.5, 20.4, 16.6, 19.2); ctx.lineTo(17.5, 6.5);
                ctx.stroke();
            } else if (n === "upload") {
                ctx.beginPath();
                ctx.moveTo(12, 15.2); ctx.lineTo(12, 4.2);
                ctx.moveTo(7.5, 8.6); ctx.lineTo(12, 4.0); ctx.lineTo(16.5, 8.6);
                ctx.moveTo(4.8, 19.5); ctx.lineTo(19.2, 19.5);
                ctx.stroke();
            } else if (n === "bookmark") {
                ctx.beginPath();
                ctx.moveTo(6.2, 4.2);
                ctx.lineTo(17.8, 4.2);
                ctx.lineTo(17.8, 20.0);
                ctx.lineTo(12.0, 15.8);
                ctx.lineTo(6.2, 20.0);
                ctx.closePath();
                if (root.filled) ctx.fill();
                ctx.stroke();
            } else if (n === "file") {
                ctx.beginPath();
                ctx.moveTo(6.2, 3.8);
                ctx.lineTo(14.0, 3.8);
                ctx.lineTo(18.2, 8.0);
                ctx.lineTo(18.2, 20.2);
                ctx.lineTo(6.2, 20.2);
                ctx.closePath();
                ctx.moveTo(13.8, 3.8); ctx.lineTo(13.8, 8.2); ctx.lineTo(18.2, 8.2);
                ctx.moveTo(9.0, 12.6); ctx.lineTo(15.4, 12.6);
                ctx.moveTo(9.0, 16.2); ctx.lineTo(13.6, 16.2);
                ctx.stroke();
            }

            ctx.restore();
        }
    }
}
