import QtQuick
import QtQuick.Layouts
import "../theme"

Item {
    id: pop
    property bool isOpen: false
    signal closeRequested()
    signal openProfilePicker()
    signal openSettings()
    signal openShortcuts()

    anchors.fill: parent
    visible: isOpen
    z: Theme.layerPopover

    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
        onClicked: pop.closeRequested()
    }

    GlassPanel {
        anchors.top: parent.top
        anchors.right: parent.right
        anchors.topMargin: 56
        anchors.rightMargin: 42
        width: 248
        height: menuCol.implicitHeight + 20
        panelRadius: 16
        elevation: "floating"
        accentRim: true

        MouseArea { anchors.fill: parent }

        ColumnLayout {
            id: menuCol
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 10
            spacing: 4

            // Active Profile Header
            RowLayout {
                Layout.fillWidth: true
                Layout.leftMargin: 6
                Layout.rightMargin: 6
                Layout.topMargin: 4
                Layout.bottomMargin: 4
                spacing: 10

                ProfileAvatarBadge {
                    badgeSize: 32
                    avatarId: App.activeProfile.avatar_id || "gold_crown"
                    isKids: !!App.activeProfile.is_kids
                    profileName: App.activeProfile.name || "M"
                    highlighted: true
                }

                Column {
                    Layout.fillWidth: true
                    spacing: 1
                    Text {
                        width: parent.width
                        text: App.activeProfile.name || App.displayName || "Main"
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        font.weight: Font.Bold
                        color: Theme.text
                        elide: Text.ElideRight
                    }
                    Text {
                        width: parent.width
                        text: App.activeProfile.is_kids ? "Kids Safe Profile" : "Private Viewer"
                        font.family: Theme.fontSans
                        font.pixelSize: 11
                        color: Theme.muted
                        elide: Text.ElideRight
                    }
                }
            }

            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 1
                color: Theme.dividerSubtle
            }

            // Inline Theme Segmented Toggle
            RowLayout {
                Layout.fillWidth: true
                Layout.leftMargin: 8
                Layout.rightMargin: 4
                Layout.topMargin: 4
                Layout.bottomMargin: 2
                spacing: 8

                Text {
                    text: "Theme"
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    font.weight: Font.Medium
                    color: Theme.textSub
                    Layout.fillWidth: true
                }

                Rectangle {
                    implicitWidth: thRow.implicitWidth + 6
                    implicitHeight: 28
                    Layout.preferredWidth: implicitWidth
                    Layout.preferredHeight: 28
                    radius: 8
                    color: Theme.surfaceTonal

                    Row {
                        id: thRow
                        anchors.centerIn: parent
                        spacing: 3

                        Rectangle {
                            width: 48
                            height: 22
                            radius: 6
                            color: !App.isDark ? Theme.gold : "transparent"
                            Text {
                                anchors.centerIn: parent
                                text: "Ivory"
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: !App.isDark ? Font.Bold : Font.Medium
                                color: !App.isDark ? Theme.ctaInk : Theme.muted
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: App.setThemeMode("light")
                            }
                        }

                        Rectangle {
                            width: 58
                            height: 22
                            radius: 6
                            color: App.isDark ? Theme.gold : "transparent"
                            Text {
                                anchors.centerIn: parent
                                text: "Obsidian"
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: App.isDark ? Font.Bold : Font.Medium
                                color: App.isDark ? Theme.ctaInk : Theme.muted
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: App.setThemeMode("dark")
                            }
                        }
                    }
                }
            }

            component MenuRow: Rectangle {
                id: mRow
                property string iconName: ""
                property string label: ""
                property string hint: ""
                property bool danger: false
                signal triggered()

                Layout.fillWidth: true
                Layout.preferredHeight: 34
                radius: 9
                color: mrHover.containsMouse
                       ? (mRow.danger ? Qt.rgba(0.86, 0.15, 0.15, 0.14) : Theme.surfaceTonalHover)
                       : "transparent"

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 8
                    anchors.rightMargin: 8
                    spacing: 9

                    AuroraIcon {
                        visible: mRow.iconName !== ""
                        name: mRow.iconName
                        iconSize: 14
                        color: mRow.danger ? Theme.dangerRed : (mrHover.containsMouse ? Theme.goldBright : Theme.textSub)
                        Layout.preferredWidth: 14
                        Layout.preferredHeight: 14
                    }
                    Text {
                        text: mRow.label
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        font.weight: mRow.danger ? Font.SemiBold : Font.Medium
                        color: mRow.danger ? Theme.dangerRed : Theme.text
                        Layout.fillWidth: true
                    }
                    Text {
                        visible: mRow.hint !== ""
                        text: mRow.hint
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        color: Theme.muted
                    }
                }

                MouseArea {
                    id: mrHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        pop.closeRequested();
                        mRow.triggered();
                    }
                }
            }

            MenuRow {
                iconName: "users"
                label: "Switch Profile"
                onTriggered: pop.openProfilePicker()
            }

            MenuRow {
                iconName: "settings"
                label: "Settings & Preferences"
                onTriggered: pop.openSettings()
            }

            MenuRow {
                iconName: "keyboard"
                label: "Keyboard Shortcuts"
                hint: "?"
                onTriggered: pop.openShortcuts()
            }

            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 1
                color: Theme.dividerSubtle
            }

            MenuRow {
                iconName: "close"
                label: "Sign Out"
                danger: true
                onTriggered: App.logout()
            }
        }
    }
}
