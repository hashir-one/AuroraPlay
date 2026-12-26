import QtQuick
import "../theme"

// High-DPI glossy 3D AuroraPlay emblem backed by bundled PNG (zero blank-Canvas mount bugs).
Item {
    id: crest
    property int emblemSize: 32
    property bool framed: false
    property bool animatedSheen: false

    width: emblemSize
    height: emblemSize

    Rectangle {
        anchors.fill: parent
        visible: crest.framed
        radius: Math.round(crest.width * 0.26)
        color: "#090A0E"
        border.width: 1
        border.color: Qt.rgba(0.96, 0.87, 0.54, 0.44)
    }

    Image {
        id: emblemImg
        anchors.fill: parent
        anchors.margins: crest.framed ? Math.round(crest.width * 0.04) : 0
        source: "qrc:/qt/qml/AuroraPlayDesktop/resources/icons/auroraplay_256.png"
        fillMode: Image.PreserveAspectFit
        smooth: true
        mipmap: true
        asynchronous: false
    }

    // Optional lightweight GPU-transform sheen (used on LoginPage; paused when hidden/inactive)
    Item {
        anchors.fill: emblemImg
        visible: crest.animatedSheen && crest.visible && Qt.application.state === Qt.ApplicationActive
        clip: true

        Rectangle {
            id: sheenStrip
            width: Math.max(8, parent.width * 0.36)
            height: parent.height * 1.6
            anchors.verticalCenter: parent.verticalCenter
            rotation: 24
            x: -width * 1.8
            gradient: Gradient {
                orientation: Gradient.Horizontal
                GradientStop { position: 0.0; color: "transparent" }
                GradientStop { position: 0.5; color: Qt.rgba(1, 1, 1, 0.24) }
                GradientStop { position: 1.0; color: "transparent" }
            }

            SequentialAnimation on x {
                running: crest.animatedSheen && crest.visible && Qt.application.state === Qt.ApplicationActive
                loops: Animation.Infinite
                PauseAnimation { duration: 2800 }
                NumberAnimation {
                    from: -sheenStrip.width * 1.8
                    to: crest.width + sheenStrip.width * 1.4
                    duration: 900
                    easing.type: Easing.InOutCubic
                }
                PauseAnimation { duration: 3200 }
            }
        }
    }
}
