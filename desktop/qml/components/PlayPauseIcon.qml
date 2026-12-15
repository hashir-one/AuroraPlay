import QtQuick

Item {
    id: icon
    property bool paused: true
    property color color: "#141005"
    property real iconSize: 16

    width: iconSize
    height: iconSize

    // Crisp symmetric Pause bars (zero font-metric / Unicode block artifacts)
    Row {
        visible: !icon.paused
        anchors.centerIn: parent
        spacing: Math.max(3, Math.round(icon.iconSize * 0.24))

        Repeater {
            model: 2
            Rectangle {
                width: Math.max(3, Math.round(icon.iconSize * 0.22))
                height: Math.round(icon.iconSize * 0.80)
                radius: Math.max(1.5, width * 0.45)
                color: icon.color
                antialiasing: true
            }
        }
    }

    // Optically-centered Play triangle
    Canvas {
        id: playCanvas
        visible: icon.paused
        anchors.fill: parent
        antialiasing: true
        onVisibleChanged: if (visible) requestPaint()
        onWidthChanged: requestPaint()
        onHeightChanged: requestPaint()
        Component.onCompleted: requestPaint()

        Connections {
            target: icon
            function onColorChanged() { playCanvas.requestPaint(); }
        }

        onPaint: {
            var ctx = getContext("2d");
            ctx.reset();
            ctx.fillStyle = String(icon.color);
            var w = width;
            var h = height;
            ctx.beginPath();
            ctx.moveTo(w * 0.26, h * 0.14);
            ctx.lineTo(w * 0.84, h * 0.50);
            ctx.lineTo(w * 0.26, h * 0.86);
            ctx.closePath();
            ctx.fill();
        }
    }
}
