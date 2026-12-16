import QtQuick
import QtQuick.Effects

// Masks child surfaces (MpvVideoItem FBO, hero backdrops, posters) to true anti-aliased rounded corners.
Item {
    id: root
    property real cornerRadius: 14
    property bool maskActive: cornerRadius > 0.5
    default property alias content: innerBox.data

    Rectangle {
        id: cornerMask
        anchors.fill: parent
        radius: root.cornerRadius
        color: "#FFFFFF"
        visible: false
        layer.enabled: root.maskActive
        layer.smooth: true
    }

    Item {
        id: innerBox
        anchors.fill: parent
        layer.enabled: root.maskActive
        layer.smooth: true
        layer.effect: MultiEffect {
            maskEnabled: true
            maskSource: cornerMask
            maskThresholdMin: 0.5
            maskSpreadAtMin: 1.0
        }
    }
}
