import QtQuick
import "../theme"

Item {
    id: eqRoot
    property bool active: true
    property color barColor: Theme.goldBright
    property real barWidth: 3
    property real barHeight: 14
    property real barSpacing: 2.5

    readonly property bool isDancing: eqRoot.active && eqRoot.visible

    implicitWidth: barWidth * 3 + barSpacing * 2
    implicitHeight: barHeight
    width: implicitWidth
    height: implicitHeight

    Row {
        anchors.fill: parent
        spacing: eqRoot.barSpacing

        Repeater {
            model: [
                { d: 460, minR: 0.28, maxR: 0.96, restR: 0.34, delay: 0 },
                { d: 590, minR: 0.32, maxR: 1.00, restR: 0.58, delay: 140 },
                { d: 510, minR: 0.24, maxR: 0.88, restR: 0.42, delay: 270 }
            ]
            delegate: Item {
                width: eqRoot.barWidth
                height: eqRoot.barHeight

                Rectangle {
                    id: eqBar
                    width: parent.width
                    anchors.bottom: parent.bottom
                    radius: Math.max(1.2, width * 0.48)
                    color: eqRoot.barColor
                    antialiasing: true
                    property real animRatio: modelData.restR
                    height: Math.max(3, Math.round((eqRoot.isDancing ? animRatio : modelData.restR) * eqRoot.barHeight))

                    SequentialAnimation {
                        id: danceAnim
                        running: eqRoot.isDancing
                        loops: Animation.Infinite
                        PauseAnimation { duration: modelData.delay }
                        NumberAnimation {
                            target: eqBar
                            property: "animRatio"
                            from: modelData.minR
                            to: modelData.maxR
                            duration: modelData.d * 0.5
                            easing.type: Easing.InOutSine
                        }
                        NumberAnimation {
                            target: eqBar
                            property: "animRatio"
                            from: modelData.maxR
                            to: modelData.minR
                            duration: modelData.d * 0.5
                            easing.type: Easing.InOutSine
                        }
                    }
                }
            }
        }
    }
}
