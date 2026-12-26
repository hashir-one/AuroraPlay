import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: modal
    property bool canHostCurrentMedia: false
    property string hostMediaTitle: ""
    property string hostMediaSubtitle: ""
    signal closeRequested()
    signal hostCurrentRequested()

    visible: false
    anchors.fill: parent
    z: 92

    property real modalScale: 0.94
    property real modalOpacity: 0.0

    readonly property string extractedCode: {
        if (!App.sync) return "";
        return App.sync.extractPartyCode(codeField.text);
    }
    readonly property var preview: (App.sync && App.sync.partyPreview) ? App.sync.partyPreview : ({})
    readonly property bool hasPreview: !!(preview && preview.code && String(preview.code).length >= 4)
    readonly property bool previewMatchesInput: hasPreview && (extractedCode === "" || String(preview.code).toUpperCase() === extractedCode.toUpperCase())
    readonly property string previewError: (App.sync && App.sync.partyPreviewError) ? App.sync.partyPreviewError : ""
    readonly property bool previewLoading: !!(App.sync && App.sync.partyPreviewLoading)

    function copyRoomCode(code) {
        if (!code) return;
        clipCopyHelper.text = String(code);
        clipCopyHelper.selectAll();
        clipCopyHelper.copy();
        App.showToast("Room code copied: " + String(code));
    }

    TextInput {
        id: clipCopyHelper
        visible: false
    }

    function openModal() {
        lookupTimer.stop();
        if (App.sync) {
            App.sync.clearPartyPreview();
        }
        codeField.text = "";
        visible = true;
        modalScale = 0.94;
        modalOpacity = 0.0;
        openAnim.restart();
        codeField.forceActiveFocus();
    }

    function closeModal() {
        lookupTimer.stop();
        visible = false;
        if (App.sync) {
            App.sync.clearPartyPreview();
        }
        modal.closeRequested();
    }

    function triggerLookup() {
        lookupTimer.stop();
        if (!App.sync) return;
        var raw = codeField.text.trim();
        if (extractedCode.length >= 4) {
            App.sync.lookupWatchParty(raw);
        }
    }

    function joinAndWatch() {
        if (!App.sync) return;
        var target = previewMatchesInput ? String(preview.code) : extractedCode;
        if (target.length < 4) return;
        App.sync.joinWatchParty(target, true);
        closeModal();
    }

    Keys.onEscapePressed: closeModal()
    Keys.onReturnPressed: {
        if (previewMatchesInput && !previewLoading) joinAndWatch();
        else triggerLookup();
    }
    Keys.onEnterPressed: {
        if (previewMatchesInput && !previewLoading) joinAndWatch();
        else triggerLookup();
    }

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: modal; property: "modalOpacity"; to: 1.0; duration: 160; easing.type: Easing.OutCubic }
        NumberAnimation { target: modal; property: "modalScale"; to: 1.0; duration: 190; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: modal.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.74) : Qt.rgba(0.07, 0.09, 0.16, 0.36)

        MouseArea {
            anchors.fill: parent
            onClicked: modal.closeModal()
        }
    }

    GlassPanel {
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.top: parent.top
        anchors.topMargin: 86
        width: Math.min(620, parent.width - 44)
        height: Math.min(parent.height - 132, Math.max(180, col.implicitHeight + 32))
        panelRadius: 20
        strong: true
        accentRim: true
        scale: modal.modalScale
        opacity: modal.modalOpacity

        MouseArea { anchors.fill: parent }

        Rectangle {
            anchors.fill: parent
            anchors.margins: 1
            radius: 19
            color: Theme.dark ? Qt.rgba(0.06, 0.07, 0.11, 0.94) : Qt.rgba(0.99, 0.98, 0.95, 0.96)
        }

        ColumnLayout {
            id: col
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 16
            spacing: 12

            RowLayout {
                Layout.fillWidth: true
                spacing: 10

                AuroraIcon {
                    name: "users"
                    iconSize: 18
                    color: Theme.goldBright
                    Layout.preferredWidth: 18
                    Layout.preferredHeight: 18
                }

                Column {
                    Layout.fillWidth: true
                    spacing: 1
                    Text {
                        text: modal.canHostCurrentMedia ? "Watch Party" : "Join Watch Party"
                        font.family: Theme.fontSans
                        font.pixelSize: 16
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        text: modal.canHostCurrentMedia
                              ? "Host this stream or join a friend's room by code"
                              : "Enter a 6-character room code or paste an invite link"
                        font.family: Theme.fontSans
                        font.pixelSize: 11
                        color: Theme.muted
                    }
                }

                GoldButton {
                    text: "Esc"
                    variant: "glass"
                    compact: true
                    onClicked: modal.closeModal()
                }
            }

            // Active room banner if user is already in a room (includes Copy Code + host control toggle for fullscreen)
            GlassPanel {
                visible: !!(App.sync && App.sync.partyActive)
                Layout.fillWidth: true
                Layout.preferredHeight: activeBannerCol.implicitHeight + 18
                panelRadius: 12
                lightweight: true
                highlighted: true

                ColumnLayout {
                    id: activeBannerCol
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 9
                    spacing: 8

                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 8

                        Rectangle {
                            implicitWidth: 8
                            implicitHeight: 8
                            Layout.preferredWidth: 8
                            Layout.preferredHeight: 8
                            radius: 4
                            color: Theme.okGreen
                        }

                        Text {
                            Layout.fillWidth: true
                            text: "ROOM " + (App.sync ? App.sync.partyCode : "") + " \u2022 " + (App.sync ? App.sync.partyMembers : 1) + " watching"
                            font.family: Theme.fontMono
                            font.pixelSize: 12
                            font.weight: Font.Bold
                            color: Theme.okGreen
                            elide: Text.ElideRight
                        }

                        GoldButton {
                            text: "Copy Code"
                            variant: "glass"
                            compact: true
                            onClicked: modal.copyRoomCode(App.sync ? App.sync.partyCode : "")
                        }

                        GoldButton {
                            text: "Leave"
                            variant: "danger"
                            compact: true
                            onClicked: if (App.sync) App.sync.leaveWatchParty()
                        }
                    }

                    RowLayout {
                        visible: !!(App.sync && App.sync.isPartyHost)
                        Layout.fillWidth: true
                        spacing: 8

                        Text {
                            Layout.fillWidth: true
                            text: "Allow Guests Control"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.DemiBold
                            color: Theme.text
                        }

                        Switch {
                            checked: !!(App.sync && App.sync.allowGuestControl)
                            onToggled: if (App.sync) App.sync.toggleGuestControl(checked)
                        }
                    }
                }
            }

            // Host This Stream Card (shown inside Theater player when no room is active yet)
            GlassPanel {
                visible: modal.canHostCurrentMedia && !(App.sync && App.sync.partyActive)
                Layout.fillWidth: true
                Layout.preferredHeight: hostCardRow.implicitHeight + 22
                panelRadius: 14
                elevation: "tonal"
                accentRim: true

                RowLayout {
                    id: hostCardRow
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 11
                    spacing: 12

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 2

                        Text {
                            text: "HOST THIS STREAM"
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            color: Theme.goldBright
                        }

                        Text {
                            Layout.fillWidth: true
                            text: modal.hostMediaTitle || "Current Video"
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                            font.weight: Font.Bold
                            color: Theme.text
                            elide: Text.ElideRight
                        }

                        Text {
                            visible: modal.hostMediaSubtitle !== ""
                            Layout.fillWidth: true
                            text: modal.hostMediaSubtitle
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            color: Theme.muted
                            elide: Text.ElideRight
                        }
                    }

                    GoldButton {
                        text: (App.sync && App.sync.partyBusy) ? "Starting..." : "Create & Host Room"
                        iconName: "users"
                        variant: "gold"
                        compact: true
                        enabledBtn: !(App.sync && App.sync.partyBusy)
                        onClicked: modal.hostCurrentRequested()
                    }
                }
            }

            RowLayout {
                visible: modal.canHostCurrentMedia && !(App.sync && App.sync.partyActive)
                Layout.fillWidth: true
                spacing: 10
                Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.dividerSubtle }
                Text {
                    text: "OR JOIN WITH CODE OR LINK"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.muted
                }
                Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.dividerSubtle }
            }

            // Input Row
            RowLayout {
                Layout.fillWidth: true
                spacing: 8

                TextField {
                    id: codeField
                    Layout.fillWidth: true
                    Layout.preferredHeight: 42
                    placeholderText: "Room code (e.g. 7K4M9P) or https://.../watch/...?party=7K4M9P"
                    font.family: Theme.fontMono
                    font.pixelSize: 13
                    color: Theme.text
                    placeholderTextColor: Theme.muted
                    selectByMouse: true
                    leftPadding: 12
                    rightPadding: 12
                    background: Rectangle {
                        radius: 12
                        color: Theme.glass
                        border.width: 1
                        border.color: codeField.activeFocus ? Theme.borderGold : Theme.border
                    }
                    Keys.onEscapePressed: modal.closeModal()
                    Keys.onReturnPressed: {
                        if (modal.previewMatchesInput && !modal.previewLoading) modal.joinAndWatch();
                        else modal.triggerLookup();
                    }
                    Keys.onEnterPressed: {
                        if (modal.previewMatchesInput && !modal.previewLoading) modal.joinAndWatch();
                        else modal.triggerLookup();
                    }
                    onTextChanged: {
                        if (text.trim().length === 0) {
                            lookupTimer.stop();
                            if (App.sync) App.sync.clearPartyPreview();
                        } else if (modal.extractedCode.length >= 6) {
                            lookupTimer.restart();
                        }
                    }
                }

                GoldButton {
                    visible: codeField.text.length > 0
                    text: "Clear"
                    variant: "glass"
                    compact: true
                    onClicked: {
                        codeField.text = "";
                        if (App.sync) App.sync.clearPartyPreview();
                        codeField.forceActiveFocus();
                    }
                }

                GoldButton {
                    text: modal.previewLoading ? "Checking..." : "Look Up"
                    variant: "glass"
                    compact: true
                    enabledBtn: modal.extractedCode.length >= 4 && !modal.previewLoading
                    onClicked: modal.triggerLookup()
                }
            }

            Text {
                visible: modal.extractedCode.length >= 4 && codeField.text.trim().toUpperCase() !== modal.extractedCode.toUpperCase()
                Layout.fillWidth: true
                text: "Detected room code: " + modal.extractedCode
                font.family: Theme.fontMono
                font.pixelSize: 11
                font.weight: Font.Bold
                color: Theme.goldBright
            }

            Rectangle {
                Layout.fillWidth: true
                implicitHeight: 1
                Layout.preferredHeight: 1
                color: Theme.borderSoft
            }

            // Loading status
            RowLayout {
                visible: modal.previewLoading
                Layout.fillWidth: true
                spacing: 10
                BusyIndicator {
                    running: visible
                    Layout.preferredWidth: 22
                    Layout.preferredHeight: 22
                }
                Text {
                    Layout.fillWidth: true
                    text: "Looking up Watch Party room " + modal.extractedCode + "..."
                    font.family: Theme.fontSans
                    font.pixelSize: 13
                    color: Theme.goldBright
                }
            }

            // Error banner
            Rectangle {
                visible: !modal.previewLoading && modal.previewError !== ""
                Layout.fillWidth: true
                implicitHeight: errTxt.implicitHeight + 16
                Layout.preferredHeight: implicitHeight
                radius: 12
                color: Qt.rgba(0.86, 0.15, 0.15, 0.13)
                border.width: 1
                border.color: Qt.rgba(0.86, 0.15, 0.15, 0.45)

                Text {
                    id: errTxt
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 8
                    text: modal.previewError
                    textFormat: Text.PlainText
                    wrapMode: Text.WordWrap
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    color: Theme.dangerRed
                }
            }

            // Idle hint
            Text {
                visible: !modal.previewLoading && !modal.hasPreview && modal.previewError === ""
                Layout.fillWidth: true
                horizontalAlignment: Text.AlignHCenter
                text: "Paste a Watch Party invite code or link to preview what's playing before you join."
                font.family: Theme.fontSans
                font.pixelSize: 12
                color: Theme.muted
                wrapMode: Text.WordWrap
            }

            // Live Room Preview Card
            GlassPanel {
                visible: !modal.previewLoading && modal.hasPreview
                Layout.fillWidth: true
                Layout.preferredHeight: previewRow.implicitHeight + 24
                panelRadius: 16
                strong: true
                accentRim: true
                highlighted: true

                RowLayout {
                    id: previewRow
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 12
                    spacing: 14

                    Rectangle {
                        Layout.preferredWidth: 56
                        Layout.preferredHeight: 80
                        Layout.alignment: Qt.AlignTop
                        radius: 10
                        color: Theme.dark ? "#13141B" : "#E5E0D5"
                        clip: true
                        border.width: 1
                        border.color: Theme.borderGold

                        AuroraIcon {
                            anchors.centerIn: parent
                            visible: previewPosterImg.status !== Image.Ready
                            name: "play"
                            iconSize: 20
                            color: Theme.goldBright
                        }

                        Image {
                            id: previewPosterImg
                            anchors.fill: parent
                            source: modal.preview.poster_url ? App.thumbSource(String(modal.preview.poster_url)) : ""
                            fillMode: Image.PreserveAspectCrop
                            asynchronous: true
                            sourceSize.width: 140
                            sourceSize.height: 200
                        }
                    }

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 4

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 8
                            Rectangle {
                                implicitWidth: codeBadgeTxt.implicitWidth + 14
                                implicitHeight: 20
                                Layout.preferredWidth: implicitWidth
                                Layout.preferredHeight: 20
                                radius: 10
                                color: Theme.okBg
                                border.width: 1
                                border.color: Theme.okGreen
                                Text {
                                    id: codeBadgeTxt
                                    anchors.centerIn: parent
                                    text: "ROOM " + String(modal.preview.code || "")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.okGreen
                                }
                            }
                            Text {
                                Layout.fillWidth: true
                                text: "Hosted by " + String(modal.preview.host_name || "Host") + " \u2022 " + Number(modal.preview.member_count || 1) + " watching"
                                textFormat: Text.PlainText
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: Font.DemiBold
                                color: Theme.goldBright
                                elide: Text.ElideRight
                            }
                        }

                        Text {
                            Layout.fillWidth: true
                            text: String(modal.preview.title || "Watch Party")
                            textFormat: Text.PlainText
                            font.family: Theme.fontSans
                            font.pixelSize: 15
                            font.weight: Font.Black
                            color: Theme.text
                            elide: Text.ElideRight
                        }

                        Text {
                            visible: String(modal.preview.subtitle || "") !== ""
                            Layout.fillWidth: true
                            text: String(modal.preview.subtitle || "")
                            textFormat: Text.PlainText
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.textSub
                            elide: Text.ElideRight
                        }

                        Text {
                            Layout.fillWidth: true
                            text: (modal.preview.playing ? "Playing" : "Paused") +
                                  (modal.preview.media_type === "live"
                                   ? " \u2022 Live TV"
                                   : (" @ " + App.formatDuration(Number(modal.preview.position_ms || 0) / 1000.0))) +
                                  " \u2022 " + (modal.preview.allow_guest_control ? "Guests can control" : "Host controls playback")
                            textFormat: Text.PlainText
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            color: Theme.muted
                            elide: Text.ElideRight
                        }
                    }

                    GoldButton {
                        Layout.alignment: Qt.AlignVCenter
                        text: (App.sync && App.sync.partyBusy) ? "Joining..." : "Join & Watch"
                        iconName: "play"
                        variant: "gold"
                        compact: true
                        enabledBtn: !(App.sync && App.sync.partyBusy)
                        onClicked: modal.joinAndWatch()
                    }
                }
            }
        }
    }

    Timer {
        id: lookupTimer
        interval: 280
        onTriggered: modal.triggerLookup()
    }
}
