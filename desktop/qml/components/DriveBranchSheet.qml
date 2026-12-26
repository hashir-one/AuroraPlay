import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: sheet
    signal closeRequested()

    visible: false
    anchors.fill: parent
    z: 95

    property var fileObj: null
    property real modalScale: 0.96
    property real modalOpacity: 0.0

    function openForFile(obj) {
        fileObj = obj;
        visible = true;
        modalScale = 0.96;
        modalOpacity = 0.0;
        openAnim.restart();
    }

    function closeSheet() {
        visible = false;
        fileObj = null;
        closeRequested();
    }

    function fmtSize(b) {
        var n = Number(b || 0);
        if (n < 1024) return n + " B";
        if (n < 1048576) return (n / 1024).toFixed(1) + " KB";
        if (n < 1073741824) return (n / 1048576).toFixed(1) + " MB";
        return (n / 1073741824).toFixed(2) + " GB";
    }

    Keys.onEscapePressed: closeSheet()

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: sheet; property: "modalOpacity"; to: 1.0; duration: 150; easing.type: Easing.OutCubic }
        NumberAnimation { target: sheet; property: "modalScale"; to: 1.0; duration: 180; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: sheet.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.72) : Qt.rgba(0.07, 0.09, 0.16, 0.36)
        MouseArea { anchors.fill: parent; onClicked: sheet.closeSheet() }
    }

    GlassPanel {
        anchors.centerIn: parent
        width: Math.min(620, parent.width - 48)
        height: Math.min(parent.height - 64, 540)
        panelRadius: 20
        strong: true
        accentRim: true
        clip: true
        scale: sheet.modalScale
        opacity: sheet.modalOpacity

        ColumnLayout {
            anchors.fill: parent
            anchors.margins: 22
            spacing: 12

            RowLayout {
                Layout.fillWidth: true
                spacing: 10
                Column {
                    Layout.fillWidth: true
                    spacing: 2
                    Text {
                        width: parent.width
                        elide: Text.ElideMiddle
                        text: sheet.fileObj ? String(sheet.fileObj.name || sheet.fileObj.path) : "Branches"
                        font.family: Theme.fontSans
                        font.pixelSize: 18
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        width: parent.width
                        elide: Text.ElideMiddle
                        text: sheet.fileObj ? String(sheet.fileObj.path || "") : ""
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: Theme.muted
                    }
                }
                GoldButton {
                    iconName: "close"
                    iconOnly: true
                    compact: true
                    variant: "ghost"
                    onClicked: sheet.closeSheet()
                }
            }

            Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.dividerSubtle }

            ScrollView {
                id: brScroll
                Layout.fillWidth: true
                Layout.fillHeight: true
                contentWidth: availableWidth
                contentHeight: brCol.implicitHeight + 8
                ScrollBar.vertical.policy: ScrollBar.AsNeeded
                clip: true

                ColumnLayout {
                    id: brCol
                    width: brScroll.availableWidth
                    spacing: 10

                    Repeater {
                        model: (sheet.fileObj && sheet.fileObj.branches) ? sheet.fileObj.branches : []
                        delegate: Rectangle {
                            readonly property bool isMain: String(modelData.name) === "main"
                            Layout.fillWidth: true
                            Layout.preferredHeight: itemCol.implicitHeight + 20
                            radius: 12
                            color: isMain ? Theme.surfaceTonalActive : Theme.surfaceTonal
                            border.width: isMain ? 1 : 0
                            border.color: Theme.borderGold

                            ColumnLayout {
                                id: itemCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 10
                                spacing: 6

                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 8
                                    Rectangle {
                                        height: 22
                                        width: bLbl.implicitWidth + 14
                                        radius: 11
                                        color: isMain ? Theme.okBg : Qt.rgba(0.96, 0.62, 0.04, 0.16)
                                        Text {
                                            id: bLbl
                                            anchors.centerIn: parent
                                            text: String(modelData.name)
                                            font.family: Theme.fontMono
                                            font.pixelSize: 10
                                            font.weight: Font.Bold
                                            color: isMain ? Theme.okGreen : Theme.warnAmber
                                        }
                                    }
                                    Text {
                                        text: sheet.fmtSize(modelData.plain_size) + (modelData.encrypted ? "  \u2022  E2E" : "")
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.textSub
                                    }
                                    Item { Layout.fillWidth: true }
                                    Text {
                                        text: String(modelData.created_at || "").replace("T", " ").replace("Z", "")
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: Theme.muted
                                    }
                                }

                                Text {
                                    visible: String(modelData.note || "") !== ""
                                    Layout.fillWidth: true
                                    wrapMode: Text.WordWrap
                                    text: String(modelData.note || "")
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.textSub
                                }

                                Flow {
                                    Layout.fillWidth: true
                                    spacing: 8
                                    GoldButton {
                                        text: "Checkout to Edit"
                                        iconName: "file"
                                        variant: "glass"
                                        compact: true
                                        onClicked: {
                                            if (App.drive) App.drive.checkoutBranch(String(modelData.commit_id), String(modelData.name));
                                        }
                                    }
                                    GoldButton {
                                        visible: !isMain
                                        text: "Merge \u2192 main"
                                        iconName: "check"
                                        variant: "gold"
                                        compact: true
                                        onClicked: {
                                            if (App.drive && sheet.fileObj) {
                                                App.drive.mergeBranch(String(sheet.fileObj.path), String(modelData.name));
                                                sheet.closeSheet();
                                            }
                                        }
                                    }
                                    GoldButton {
                                        visible: !isMain
                                        text: "Discard"
                                        variant: "danger"
                                        compact: true
                                        onClicked: {
                                            if (App.drive && sheet.fileObj) {
                                                App.drive.dropBranch(String(sheet.fileObj.path), String(modelData.name));
                                                sheet.closeSheet();
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }

            RowLayout {
                Layout.fillWidth: true
                Text {
                    text: "Merges swap branch pointers instantly (0 bytes uploaded). Old blobs stay until Garbage Collect."
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    color: Theme.muted
                    Layout.fillWidth: true
                    wrapMode: Text.WordWrap
                }
                GoldButton {
                    text: "Close"
                    variant: "ghost"
                    compact: true
                    onClicked: sheet.closeSheet()
                }
            }
        }
    }
}
