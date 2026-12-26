import QtQuick
import QtQuick.Layouts
import "../theme"

// Calm 3-Zone TitleBar (Crest | Unified Command Pill | Party? · Activity Pulse · Profile Menu · Win)
Item {
    id: bar
    property bool isTheaterMode: false
    property string theaterTitle: ""
    property bool isMaximized: false
    property bool activityOpen: false
    property bool profileMenuOpen: false
    signal openSearch()
    signal openJoinParty()
    signal toggleActivity()
    signal toggleProfileMenu()
    signal goBack()
    signal minimizeRequested()
    signal maximizeRequested()
    signal closeRequested()

    implicitHeight: 50
    height: 50

    readonly property bool hasAttentionDot: (App.downloads && App.downloads.activeCount > 0) ||
                                            (App.updater && App.updater.updateAvailable) ||
                                            (App.clusterWorkers > 0)

    // Subtle frosted translucent top bar
    Rectangle {
        anchors.fill: parent
        color: Theme.railBg

        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            height: 1
            color: Theme.dividerSubtle
        }
    }

    // Native window drag surface
    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.LeftButton
        onPressed: WindowHelper.startSystemDrag()
        onDoubleClicked: WindowHelper.toggleMaximizeRestore()
    }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: 16
        anchors.rightMargin: 10
        spacing: 12

        // Left: Brand or Back button in Theater
        Row {
            Layout.alignment: Qt.AlignVCenter
            spacing: 10

            AuroraCrest {
                visible: !bar.isTheaterMode
                emblemSize: 28
                framed: true
                animatedSheen: false
                anchors.verticalCenter: parent.verticalCenter
            }

            AuroraWordmark {
                visible: !bar.isTheaterMode
                fontSize: 16
                anchors.verticalCenter: parent.verticalCenter
            }

            GoldButton {
                visible: bar.isTheaterMode
                text: bar.width < 1080 ? "Back" : "Library"
                iconName: "arrow_left"
                variant: "ghost"
                compact: true
                anchors.verticalCenter: parent.verticalCenter
                onClicked: bar.goBack()
            }
        }

        // Center: Unified Command & Search Pill (empty during Theater to avoid duplicate title)
        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true

            Rectangle {
                visible: !bar.isTheaterMode && App.profileSelected
                anchors.centerIn: parent
                width: Math.max(180, Math.min(430, parent.width - 16))
                height: 34
                radius: 17
                color: searchHover.containsMouse ? Theme.glassHover : Theme.surfaceTonal
                border.width: 1
                border.color: searchHover.containsMouse ? Theme.borderGold : Theme.borderSoft
                Behavior on color { ColorAnimation { duration: 130 } }

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 14
                    anchors.rightMargin: 10
                    spacing: 8

                    AuroraIcon {
                        name: "search"
                        iconSize: 14
                        color: Theme.goldBright
                        Layout.preferredWidth: 14
                        Layout.preferredHeight: 14
                    }

                    Text {
                        Layout.fillWidth: true
                        text: bar.width < 1120 ? "Search..." : "Search or command..."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.muted
                        elide: Text.ElideRight
                    }

                    Rectangle {
                        visible: bar.width >= 1060
                        implicitWidth: kbdTxt.implicitWidth + 12
                        implicitHeight: 20
                        Layout.preferredWidth: implicitWidth
                        Layout.preferredHeight: 20
                        radius: 6
                        color: Theme.glass
                        Text {
                            id: kbdTxt
                            anchors.centerIn: parent
                            text: "Ctrl+K"
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            color: Theme.textSub
                        }
                    }
                }

                MouseArea {
                    id: searchHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: bar.openSearch()
                }
            }
        }

        // Right: Party? · Activity Pulse · Profile Avatar Menu · Window Controls
        Row {
            Layout.alignment: Qt.AlignVCenter
            spacing: 6

            // Compact Watch Party trigger (highlighted badge when room active)
            Rectangle {
                visible: App.authenticated && App.profileSelected && (!bar.isTheaterMode || !!(App.sync && App.sync.partyActive))
                height: 30
                width: partyRow.implicitWidth + 16
                radius: 15
                color: (App.sync && App.sync.partyActive)
                       ? Theme.okBg
                       : (partyHover.containsMouse ? Theme.surfaceTonalHover : "transparent")
                border.width: (App.sync && App.sync.partyActive) ? 1 : 0
                border.color: Theme.okGreen
                anchors.verticalCenter: parent.verticalCenter

                Row {
                    id: partyRow
                    anchors.centerIn: parent
                    spacing: 6
                    Rectangle {
                        visible: !!(App.sync && App.sync.partyActive)
                        width: 6
                        height: 6
                        radius: 3
                        color: Theme.okGreen
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    AuroraIcon {
                        visible: !(App.sync && App.sync.partyActive)
                        name: "users"
                        iconSize: 14
                        color: partyHover.containsMouse ? Theme.goldBright : Theme.textSub
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    Text {
                        text: (App.sync && App.sync.partyActive)
                              ? (App.sync.partyCode + " \u2022 " + App.sync.partyMembers)
                              : "Party"
                        font.family: (App.sync && App.sync.partyActive) ? Theme.fontMono : Theme.fontSans
                        font.pixelSize: 11
                        font.weight: Font.SemiBold
                        color: (App.sync && App.sync.partyActive) ? Theme.okGreen : Theme.textSub
                        anchors.verticalCenter: parent.verticalCenter
                    }
                }

                MouseArea {
                    id: partyHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: bar.openJoinParty()
                }
            }

            // Activity & Cluster Pulse Trigger
            Rectangle {
                visible: App.authenticated
                width: 32
                height: 32
                radius: 10
                color: (bar.activityOpen || actHover.containsMouse) ? Theme.surfaceTonalHover : "transparent"
                anchors.verticalCenter: parent.verticalCenter

                AuroraIcon {
                    anchors.centerIn: parent
                    name: "activity"
                    iconSize: 15
                    color: bar.activityOpen ? Theme.goldBright : Theme.textSub
                }

                Rectangle {
                    visible: bar.hasAttentionDot
                    width: 6
                    height: 6
                    radius: 3
                    anchors.top: parent.top
                    anchors.right: parent.right
                    anchors.topMargin: 6
                    anchors.rightMargin: 6
                    color: (App.updater && App.updater.updateAvailable)
                           ? Theme.gold
                           : (App.downloads && App.downloads.activeCount > 0 ? Theme.goldBright : Theme.okGreen)
                }

                MouseArea {
                    id: actHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: bar.toggleActivity()
                }
            }

            // Profile Avatar Dropdown Trigger (houses Theme, Switch Profile, Settings, Shortcuts, Sign Out)
            Rectangle {
                visible: App.profileSelected
                height: 32
                width: profRow.implicitWidth + 12
                radius: 16
                color: (bar.profileMenuOpen || profHover.containsMouse) ? Theme.surfaceTonalHover : Theme.surfaceTonal
                anchors.verticalCenter: parent.verticalCenter

                Row {
                    id: profRow
                    anchors.centerIn: parent
                    spacing: 5

                    ProfileAvatarBadge {
                        badgeSize: 22
                        avatarId: App.activeProfile.avatar_id || "gold_crown"
                        isKids: !!App.activeProfile.is_kids
                        profileName: App.activeProfile.name || "M"
                        highlighted: true
                        anchors.verticalCenter: parent.verticalCenter
                    }

                    AuroraIcon {
                        name: "chevron_down"
                        iconSize: 11
                        color: Theme.muted
                        anchors.verticalCenter: parent.verticalCenter
                    }
                }

                MouseArea {
                    id: profHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: bar.toggleProfileMenu()
                }
            }

            // Window Caption Buttons
            Row {
                spacing: 2
                anchors.verticalCenter: parent.verticalCenter

                Repeater {
                    model: [
                        { id: "min", icon: "win_min" },
                        { id: "max", icon: bar.isMaximized ? "win_restore" : "win_max" },
                        { id: "cls", icon: "close" }
                    ]
                    delegate: Rectangle {
                        width: 32
                        height: 30
                        radius: 8
                        color: capMouse.containsMouse
                               ? (modelData.id === "cls" ? "#DC2626" : Theme.surfaceTonalHover)
                               : "transparent"
                        Behavior on color { ColorAnimation { duration: 120 } }

                        AuroraIcon {
                            anchors.centerIn: parent
                            name: modelData.icon
                            iconSize: modelData.id === "cls" ? 13 : 14
                            strokeWidth: 1.8
                            color: (capMouse.containsMouse && modelData.id === "cls") ? "#FFFFFF" : Theme.textSub
                        }

                        MouseArea {
                            id: capMouse
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: {
                                if (modelData.id === "min") bar.minimizeRequested();
                                else if (modelData.id === "max") bar.maximizeRequested();
                                else bar.closeRequested();
                            }
                        }
                    }
                }
            }
        }
    }
}
