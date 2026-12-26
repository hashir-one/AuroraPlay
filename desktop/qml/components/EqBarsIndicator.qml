import QtQuick
import "../theme"

// Lightweight transform-scaled EQ indicator (~8.3 FPS Timer, paused when hidden/inactive)
// to avoid continuous 60Hz full-window OpenGL redraws on integrated GPUs.
Item {
    id: eqRoot
    property bool active: true
    property color barColor: Theme.goldBright
    property real barWidth: 3
    property real barHeight: 14
    property real barSpacing: 2.5

    readonly property bool isDancing: eqRoot.active && eqRoot.visible && Qt.application.state === Qt.ApplicationActive
    property int _step: 0
    readonly property var _frames: [
        [0.42, 0.92, 0.56],
        [0.78, 0.52, 0.88],
        [0.95, 0.74, 0.36],
        [0.54, 1.00, 0.70],
        [0.32, 0.62, 0.90],
        [0.68, 0.38, 0.52]
    ]
    readonly property var _rest: [0.34, 0.58, 0.42]

    implicitWidth: barWidth * 3 + barSpacing * 2
    implicitHeight: barHeight
    width: implicitWidth
    height: implicitHeight

    Timer {
        interval: 120
        repeat: true
        running: eqRoot.isDancing
        onTriggered: eqRoot._step = (eqRoot._step + 1) % eqRoot._frames.length
    }

    Row {
        anchors.fill: parent
        spacing: eqRoot.barSpacing

        Repeater {
            model: 3
            delegate: Item {
                width: eqRoot.barWidth
                height: eqRoot.barHeight

                Rectangle {
                    width: parent.width
                    height: eqRoot.barHeight
                    radius: Math.max(1.2, width * 0.48)
                    color: eqRoot.barColor
                    antialiasing: true
                    transform: Scale {
                        origin.x: 0
                        origin.y: eqRoot.barHeight
                        yScale: eqRoot.isDancing
                                ? eqRoot._frames[eqRoot._step][index]
                                : eqRoot._rest[index]
                    }
                }
            }
        }
    }
}
