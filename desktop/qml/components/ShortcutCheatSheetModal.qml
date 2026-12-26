import QtQuick
import QtQuick.Layouts
import "../theme"

Item {
    id: sheet
    visible: false
    anchors.fill: parent
    z: Theme.layerModal + 4

    property real modalOpacity: 0.0
    property real modalScale: 0.95

    function openModal() {
        visible = true;
        modalOpacity = 0.0;
        modalScale = 0.95;
        openAnim.restart();
        forceActiveFocus();
    }

    function closeModal() {
        visible = false;
    }

    Keys.onEscapePressed: closeModal()

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: sheet; property: "modalOpacity"; to: 1.0; duration: 150; easing.type: Easing.OutCubic }
        NumberAnimation { target: sheet; property: "modalScale"; to: 1.0; duration: 180; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: sheet.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.72) : Qt.rgba(0.07, 0.09, 0.16, 0.34)
        MouseArea {
            anchors.fill: parent
            onClicked: sheet.closeModal()
        }
    }

    component ShortcutRow: RowLayout {
        property string desc: ""
        property string keys: ""
        Layout.fillWidth: true
        Layout.preferredHeight: 30
        spacing: 10

        Text {
            text: desc
            font.family: Theme.fontSans
            font.pixelSize: 12
            color: Theme.textSub
            Layout.fillWidth: true
        }
        Rectangle {
            implicitWidth: kLbl.implicitWidth + 14
            implicitHeight: 22
            Layout.preferredWidth: implicitWidth
            Layout.preferredHeight: 22
            radius: 6
            color: Theme.surfaceTonal
            Text {
                id: kLbl
                anchors.centerIn: parent
                text: keys
                font.family: Theme.fontMono
                font.pixelSize: 10
                font.weight: Font.Bold
                color: Theme.text
            }
        }
    }

    GlassPanel {
        anchors.centerIn: parent
        width: Math.min(620, parent.width - 48)
        height: contentCol.implicitHeight + 36
        panelRadius: 20
        elevation: "floating"
        accentRim: true
        opacity: sheet.modalOpacity
        scale: sheet.modalScale

        MouseArea { anchors.fill: parent }

        ColumnLayout {
            id: contentCol
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 18
            spacing: 14

            RowLayout {
                Layout.fillWidth: true
                AuroraIcon {
                    name: "keyboard"
                    iconSize: 18
                    color: Theme.goldBright
                    Layout.preferredWidth: 18
                    Layout.preferredHeight: 18
                }
                Text {
                    text: "Keyboard Shortcuts"
                    font.family: Theme.fontSans
                    font.pixelSize: 17
                    font.weight: Font.Black
                    color: Theme.text
                    Layout.fillWidth: true
                }
                GoldButton {
                    text: "Esc"
                    variant: "ghost"
                    compact: true
                    onClicked: sheet.closeModal()
                }
            }

            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 1
                color: Theme.dividerSubtle
            }

            GridLayout {
                Layout.fillWidth: true
                columns: parent.width < 480 ? 1 : 2
                columnSpacing: 26
                rowSpacing: 14

                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: 2
                    Text {
                        text: "GLOBAL & MUSIC"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        font.letterSpacing: 1.0
                        color: Theme.goldBright
                        Layout.bottomMargin: 4
                    }
                    ShortcutRow { desc: "Command & Search Palette"; keys: "Ctrl+K" }
                    ShortcutRow { desc: "Keyboard Shortcuts"; keys: "?" }
                    ShortcutRow { desc: "Zen Mode (Hide Sidebar)"; keys: "Shift+F" }
                    ShortcutRow { desc: "Music Play / Pause"; keys: "Space" }
                    ShortcutRow { desc: "Aurora Deep Bass"; keys: "B" }
                    ShortcutRow { desc: "Mute Music"; keys: "M" }
                    ShortcutRow { desc: "Close Overlay / Drawer"; keys: "Esc" }
                }

                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: 2
                    Text {
                        text: "THEATER PLAYBACK"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        font.letterSpacing: 1.0
                        color: Theme.goldBright
                        Layout.bottomMargin: 4
                    }
                    ShortcutRow { desc: "Play / Pause"; keys: "Space / K" }
                    ShortcutRow { desc: "Seek Backward 10s"; keys: "\u2190 / J" }
                    ShortcutRow { desc: "Seek Forward 10s"; keys: "\u2192 / L" }
                    ShortcutRow { desc: "Volume Up / Down"; keys: "\u2191 / \u2193" }
                    ShortcutRow { desc: "Brightness Up / Down"; keys: "Shift+\u2191/\u2193" }
                    ShortcutRow { desc: "Toggle Inspector Drawer"; keys: "I" }
                    ShortcutRow { desc: "Picture-in-Picture"; keys: "P" }
                    ShortcutRow { desc: "Fullscreen"; keys: "F" }
                }
            }
        }
    }
}
