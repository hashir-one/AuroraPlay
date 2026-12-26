import QtQuick
import "../theme"

// Multi-layer Liquid Glass Panel replicating home.html & Android auroraPureGlass cleanly with corner-accurate domes
Item {
    id: panel
    property bool strong: false
    property bool lightweight: false
    property bool highlighted: false
    property bool accentRim: false
    property bool interactiveLift: false
    property string elevation: "elevated" // "flat" | "tonal" | "elevated" | "floating"
    property real panelRadius: 18
    property int panelPadding: 0

    readonly property bool isFlat: elevation === "flat"
    readonly property bool isTonal: elevation === "tonal"
    readonly property bool isFloating: elevation === "floating"

    default property alias content: innerContainer.data

    scale: interactiveLift && highlighted ? 1.015 : 1.0
    Behavior on scale { NumberAnimation { duration: 170; easing.type: Easing.OutCubic } }

    // Soft concentric rounded drop-shadow halo (zero protruding square edges)
    Rectangle {
        visible: (!panel.isFlat && !panel.isTonal) && (!panel.lightweight || panel.highlighted || panel.isFloating)
        anchors.fill: parent
        anchors.topMargin: panel.isFloating ? 6 : 4
        anchors.bottomMargin: panel.isFloating ? -6 : -4
        anchors.leftMargin: panel.isFloating ? -2 : -1
        anchors.rightMargin: panel.isFloating ? -2 : -1
        radius: panel.panelRadius + 2
        color: panel.highlighted ? Theme.auraGold : Theme.shadowColor
        opacity: panel.highlighted ? 0.34 : (panel.isFloating ? 0.34 : 0.22)
        Behavior on opacity { NumberAnimation { duration: 180 } }
    }

    Rectangle {
        visible: (!panel.isFlat && !panel.isTonal) && (!panel.lightweight || panel.isFloating)
        anchors.fill: parent
        anchors.topMargin: panel.isFloating ? 12 : 8
        anchors.bottomMargin: panel.isFloating ? -12 : -8
        anchors.leftMargin: panel.isFloating ? -6 : -4
        anchors.rightMargin: panel.isFloating ? -6 : -4
        radius: panel.panelRadius + (panel.isFloating ? 7 : 5)
        color: Theme.shadowColor
        opacity: panel.isFloating ? 0.20 : 0.12
    }

    // Frosted translucent vertical gradient body + prismatic rim
    Rectangle {
        id: glassBody
        anchors.fill: parent
        radius: panel.panelRadius
        border.width: panel.isFlat ? 0 : (panel.isTonal ? (panel.highlighted || panel.accentRim ? 1 : 0) : 1)
        border.color: (panel.highlighted || panel.accentRim) ? Theme.borderGold : Theme.border
        Behavior on border.color { ColorAnimation { duration: 180 } }

        color: panel.isFlat
               ? "transparent"
               : (panel.isTonal
                  ? (panel.highlighted ? Theme.surfaceTonalActive : Theme.surfaceTonal)
                  : "transparent")

        gradient: (panel.isFlat || panel.isTonal) ? null : elevatedGrad

        Gradient {
            id: elevatedGrad
            GradientStop {
                position: 0.0
                color: panel.highlighted
                       ? (Theme.dark ? Qt.rgba(0.83, 0.69, 0.22, 0.22) : Qt.rgba(1.0, 0.98, 0.90, 0.90))
                       : (panel.isFloating
                          ? (Theme.dark ? Qt.rgba(0.065, 0.075, 0.105, 0.95) : Qt.rgba(0.992, 0.986, 0.968, 0.96))
                          : (panel.strong ? Theme.glassStrongTop : Theme.glassTop))
            }
            GradientStop {
                position: 1.0
                color: panel.highlighted
                       ? (Theme.dark ? Qt.rgba(0.10, 0.08, 0.04, 0.90) : Qt.rgba(0.98, 0.95, 0.86, 0.74))
                       : (panel.isFloating
                          ? (Theme.dark ? Qt.rgba(0.045, 0.052, 0.078, 0.96) : Qt.rgba(0.972, 0.962, 0.935, 0.97))
                          : (panel.strong ? Theme.glassStrongBot : Theme.glassBot))
            }
        }

        // Corner-accurate curved Liquid Glass dome glare across upper 46%
        Rectangle {
            visible: !panel.isFlat && !panel.isTonal && !panel.lightweight && !panel.isFloating
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.leftMargin: 1
            anchors.rightMargin: 1
            anchors.topMargin: 1
            height: Math.max(12, Math.round(parent.height * 0.46))
            topLeftRadius: Math.max(0, panel.panelRadius - 1)
            topRightRadius: Math.max(0, panel.panelRadius - 1)
            bottomLeftRadius: 0
            bottomRightRadius: 0
            gradient: Gradient {
                GradientStop { position: 0.0; color: Theme.glossDomeTop }
                GradientStop { position: 0.48; color: Theme.glossDomeMid }
                GradientStop { position: 1.0; color: "transparent" }
            }
        }

        // Top bright white specular lip
        Rectangle {
            visible: !panel.isFlat && !panel.isTonal
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.leftMargin: Math.round(panel.panelRadius * 0.48)
            anchors.rightMargin: Math.round(panel.panelRadius * 0.48)
            anchors.topMargin: 1
            height: 1
            color: (panel.highlighted || panel.accentRim)
                   ? Qt.rgba(1.0, 0.95, 0.78, Theme.dark ? 0.56 : 0.98)
                   : Theme.specular
            opacity: Theme.dark ? 0.65 : 0.96
        }

        Item {
            id: innerContainer
            anchors.fill: parent
        }
    }
}
