import QtQuick
import "../theme"

// Android-matched avatar color & emblem badges
Item {
    id: badge
    property string avatarId: "gold_crown"
    property bool isKids: false
    property string profileName: "M"
    property int badgeSize: 36
    property bool highlighted: false

    width: badgeSize
    height: badgeSize

    readonly property color gradStart: {
        if (isKids || avatarId === "mint_leaf") return "#0E7490";
        if (avatarId === "crimson_bolt") return "#7F1D1D";
        if (avatarId === "amber_star") return "#78350F";
        if (avatarId === "cobalt_wave") return "#1E3A8A";
        if (avatarId === "obsidian_diamond") return "#312E81";
        return "#855E12";
    }
    readonly property color gradEnd: {
        if (isKids || avatarId === "mint_leaf") return "#10B981";
        if (avatarId === "crimson_bolt") return "#EF4444";
        if (avatarId === "amber_star") return "#F59E0B";
        if (avatarId === "cobalt_wave") return "#3B82F6";
        if (avatarId === "obsidian_diamond") return "#8B5CF6";
        return "#D4AF37";
    }
    readonly property string iconKey: {
        if (isKids || avatarId === "mint_leaf") return "smile";
        if (avatarId === "crimson_bolt") return "bolt";
        if (avatarId === "amber_star") return "star";
        if (avatarId === "cobalt_wave") return "wave";
        if (avatarId === "obsidian_diamond") return "diamond";
        return "";
    }

    Rectangle {
        anchors.fill: parent
        radius: Math.round(badge.badgeSize * 0.30)
        border.width: highlighted ? 2 : 1
        border.color: highlighted ? "#FAE39C" : Qt.rgba(1, 1, 1, 0.38)
        gradient: Gradient {
            GradientStop { position: 0.0; color: badge.gradStart }
            GradientStop { position: 1.0; color: badge.gradEnd }
        }

        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 1
            anchors.bottomMargin: 0
            height: Math.round(parent.height * 0.50)
            topLeftRadius: Math.max(0, parent.radius - 1)
            topRightRadius: Math.max(0, parent.radius - 1)
            bottomLeftRadius: 0
            bottomRightRadius: 0
            gradient: Gradient {
                GradientStop { position: 0.0; color: Qt.rgba(1, 1, 1, 0.36) }
                GradientStop { position: 1.0; color: "transparent" }
            }
        }

        AuroraIcon {
            visible: badge.iconKey !== ""
            anchors.centerIn: parent
            name: badge.iconKey
            filled: badge.iconKey === "star" || badge.iconKey === "diamond" || badge.iconKey === "bolt"
            iconSize: Math.max(12, Math.round(badge.badgeSize * 0.48))
            color: "#FFFFFF"
        }

        Text {
            visible: badge.iconKey === ""
            anchors.centerIn: parent
            text: (badge.profileName || "A").slice(0, 1).toUpperCase()
            font.family: Theme.fontSans
            font.pixelSize: Math.max(11, Math.round(badge.badgeSize * 0.44))
            font.weight: Font.Black
            color: "#FFFFFF"
        }
    }
}
