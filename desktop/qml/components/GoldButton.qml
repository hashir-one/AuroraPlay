import QtQuick
import "../theme"

Item {
    id: btn
    property string text: ""
    property string badge: ""
    property string iconName: ""
    property bool iconFilled: false
    property real iconSize: compact ? 13 : 14
    property string iconGlyph: ""
    property string variant: "gold" // "gold" | "glass" | "heroGlass" | "danger"
    property bool compact: false
    property bool iconOnly: false
    property bool enabledBtn: true
    property real hoverSweep: -0.5
    signal clicked()

    implicitHeight: compact ? 34 : 44
    implicitWidth: iconOnly
                   ? (compact ? 36 : 44)
                   : Math.max(compact ? 72 : 118, row.implicitWidth + (compact ? 26 : 36))
    opacity: enabledBtn ? 1.0 : 0.52

    scale: mouseArea.pressed && enabledBtn ? 0.975 : (mouseArea.containsMouse && enabledBtn ? 1.022 : 1.0)
    Behavior on scale { NumberAnimation { duration: 130; easing.type: Easing.OutCubic } }

    Rectangle {
        anchors.fill: parent
        anchors.topMargin: 3
        anchors.bottomMargin: -3
        anchors.leftMargin: -1
        anchors.rightMargin: -1
        radius: (compact ? 11 : 14) + 2
        visible: btn.variant === "gold" && btn.enabledBtn
        color: Theme.auraGold
        opacity: mouseArea.containsMouse ? 0.52 : 0.28
        Behavior on opacity { NumberAnimation { duration: 150 } }
    }

    Rectangle {
        id: pill
        anchors.fill: parent
        radius: compact ? 11 : 14
        clip: true
        border.width: 1
        border.color: btn.variant === "gold"
                      ? Qt.rgba(1.0, 0.96, 0.84, 0.88)
                      : (btn.variant === "danger"
                         ? Qt.rgba(0.86, 0.15, 0.15, 0.45)
                         : (btn.variant === "heroGlass"
                            ? (mouseArea.containsMouse ? Qt.rgba(0.98, 0.89, 0.61, 0.72) : Qt.rgba(1.0, 1.0, 1.0, 0.28))
                            : (mouseArea.containsMouse ? Theme.borderGold : Theme.border)))

        gradient: Gradient {
            orientation: Gradient.Horizontal
            GradientStop {
                position: 0.0
                color: btn.variant === "gold" ? Theme.ctaStart
                       : (btn.variant === "danger" ? Qt.rgba(0.86, 0.15, 0.15, 0.16)
                          : (btn.variant === "heroGlass"
                             ? (mouseArea.containsMouse ? Qt.rgba(1, 1, 1, 0.24) : Qt.rgba(0.07, 0.08, 0.12, 0.64))
                             : (mouseArea.containsMouse ? Theme.glassHover : Theme.glassStrongTop)))
            }
            GradientStop {
                position: 0.5
                color: btn.variant === "gold" ? Theme.ctaMid
                       : (btn.variant === "danger" ? Qt.rgba(0.86, 0.15, 0.15, 0.16)
                          : (btn.variant === "heroGlass"
                             ? (mouseArea.containsMouse ? Qt.rgba(1, 1, 1, 0.20) : Qt.rgba(0.05, 0.06, 0.09, 0.72))
                             : (mouseArea.containsMouse ? Theme.glassHover : Theme.glassStrongBot)))
            }
            GradientStop {
                position: 1.0
                color: btn.variant === "gold" ? Theme.ctaEnd
                       : (btn.variant === "danger" ? Qt.rgba(0.86, 0.15, 0.15, 0.16)
                          : (btn.variant === "heroGlass"
                             ? (mouseArea.containsMouse ? Qt.rgba(1, 1, 1, 0.22) : Qt.rgba(0.05, 0.06, 0.09, 0.72))
                             : (mouseArea.containsMouse ? Theme.glassHover : Theme.glassStrongBot)))
            }
        }

        // Corner-accurate upper liquid dome highlight
        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 1
            anchors.bottomMargin: 0
            height: Math.round(parent.height * 0.50)
            topLeftRadius: pill.radius - 1
            topRightRadius: pill.radius - 1
            bottomLeftRadius: 0
            bottomRightRadius: 0
            gradient: Gradient {
                GradientStop { position: 0.0; color: Qt.rgba(1, 1, 1, btn.variant === "gold" ? 0.34 : (btn.variant === "heroGlass" ? 0.16 : (Theme.dark ? 0.14 : 0.65))) }
                GradientStop { position: 1.0; color: "transparent" }
            }
        }

        // Specular top lip
        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.leftMargin: 10
            anchors.rightMargin: 10
            anchors.topMargin: 1
            height: 1
            color: Qt.rgba(1, 1, 1, btn.variant === "gold" ? 0.84 : (btn.variant === "heroGlass" ? 0.36 : (Theme.dark ? 0.28 : 0.96)))
        }
    }

    Row {
        id: row
        anchors.centerIn: parent
        spacing: (btn.text !== "" && (btn.iconName !== "" || btn.iconGlyph !== "")) ? (compact ? 6 : 8) : 0

        AuroraIcon {
            visible: btn.iconName !== ""
            name: btn.iconName
            filled: btn.iconFilled
            iconSize: btn.iconSize
            color: btn.variant === "gold" ? Theme.ctaInk : (btn.variant === "danger" ? Theme.dangerRed : (btn.variant === "heroGlass" ? "#F8FAFC" : Theme.text))
            anchors.verticalCenter: parent.verticalCenter
        }

        Text {
            visible: btn.iconName === "" && btn.iconGlyph !== ""
            text: btn.iconGlyph
            font.family: Theme.fontSans
            font.pixelSize: compact ? 12 : 14
            font.weight: Font.Bold
            color: btn.variant === "gold" ? Theme.ctaInk : (btn.variant === "danger" ? Theme.dangerRed : (btn.variant === "heroGlass" ? "#F8FAFC" : Theme.text))
            anchors.verticalCenter: parent.verticalCenter
        }

        Text {
            visible: btn.text !== ""
            text: btn.text
            font.family: Theme.fontSans
            font.pixelSize: compact ? 13 : 14
            font.weight: btn.variant === "gold" ? Font.Bold : Font.DemiBold
            color: btn.variant === "gold" ? Theme.ctaInk : (btn.variant === "danger" ? Theme.dangerRed : (btn.variant === "heroGlass" ? "#F8FAFC" : Theme.text))
            anchors.verticalCenter: parent.verticalCenter
        }

        Rectangle {
            visible: btn.badge !== ""
            radius: 6
            height: 20
            width: badgeTxt.implicitWidth + 12
            color: btn.variant === "gold" ? Qt.rgba(0.08, 0.06, 0.02, 0.14) : Qt.rgba(0.83, 0.69, 0.22, 0.16)
            anchors.verticalCenter: parent.verticalCenter

            Text {
                id: badgeTxt
                anchors.centerIn: parent
                text: btn.badge
                font.family: Theme.fontMono
                font.pixelSize: 11
                font.weight: Font.Bold
                color: btn.variant === "gold" ? Theme.ctaInk : Theme.goldBright
            }
        }
    }

    MouseArea {
        id: mouseArea
        anchors.fill: parent
        hoverEnabled: true
        cursorShape: enabledBtn ? Qt.PointingHandCursor : Qt.ArrowCursor
        onClicked: if (enabledBtn) btn.clicked()
    }
}
