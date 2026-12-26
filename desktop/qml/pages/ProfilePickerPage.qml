import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

// Android-matched Who's Watching Picker with Avatar Styles & Liquid Glass Modals
Item {
    id: pickerPage
    property bool editMode: false
    property int pinTargetId: 0
    property string pinTargetName: ""
    property string pinErrText: ""
    property bool modalOpen: false
    property int editingProfileId: 0
    property bool editingHasPin: false
    property bool editingClearPin: false
    property int pendingDeleteId: 0
    property string selectedAvatarId: "gold_crown"

    // Prevent Main RowLayout content underneath from bleeding through during transitions
    Rectangle {
        anchors.fill: parent
        color: Theme.dark ? Qt.rgba(0.03, 0.04, 0.06, 0.96) : Qt.rgba(0.97, 0.96, 0.94, 0.96)
    }

    readonly property var avatarOptions: [
        "gold_crown",
        "mint_leaf",
        "crimson_bolt",
        "amber_star",
        "cobalt_wave",
        "obsidian_diamond"
    ]

    Connections {
        target: App
        function onPinChallengeRequired(profileId, profileName, err) {
            pickerPage.pinTargetId = profileId;
            pickerPage.pinTargetName = profileName;
            pickerPage.pinErrText = err;
            pinInput.text = "";
            pinPopup.visible = true;
            pinInput.forceActiveFocus();
        }
    }

    Flickable {
        id: pickerFlick
        anchors.fill: parent
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        contentWidth: width
        contentHeight: Math.max(height, profileCol.implicitHeight + 56)

        ScrollBar.vertical: ScrollBar {
            policy: ScrollBar.AsNeeded
            width: 8
        }

        ColumnLayout {
            id: profileCol
            x: Math.round((pickerFlick.width - width) * 0.5)
            y: Math.max(28, Math.round((pickerFlick.height - implicitHeight) * 0.5))
            width: Math.min(860, pickerFlick.width - 48)
            spacing: 24

        Column {
            Layout.alignment: Qt.AlignHCenter
            spacing: 6

            AuroraWordmark {
                anchors.horizontalCenter: parent.horizontalCenter
                fontSize: 16
            }

            Text {
                anchors.horizontalCenter: parent.horizontalCenter
                text: pickerPage.editMode ? "Manage Profiles" : "Who's Watching?"
                font.family: Theme.fontSans
                font.pixelSize: 30
                font.weight: Font.Black
                color: Theme.text
            }
            Text {
                anchors.horizontalCenter: parent.horizontalCenter
                text: "Profiles isolate Continue Watching, My List, Favorites, and Kids filtering."
                font.family: Theme.fontSans
                font.pixelSize: 13
                color: Theme.muted
            }
        }

        Flow {
            Layout.alignment: Qt.AlignHCenter
            Layout.fillWidth: true
            spacing: 16

            Repeater {
                model: App.profiles
                delegate: GlassPanel {
                    readonly property bool isCurrent: !!(App.activeProfile && App.activeProfile.id === modelData.id)
                    width: 174
                    height: 204
                    panelRadius: 20
                    strong: true
                    highlighted: pMouse.containsMouse || isCurrent
                    interactiveLift: true

                    Column {
                        anchors.centerIn: parent
                        spacing: 10
                        width: parent.width - 20

                        Item {
                            anchors.horizontalCenter: parent.horizontalCenter
                            width: 78
                            height: 78

                            ProfileAvatarBadge {
                                anchors.centerIn: parent
                                badgeSize: 74
                                avatarId: modelData.avatar_id || "gold_crown"
                                isKids: !!modelData.is_kids
                                profileName: modelData.name || "P"
                                highlighted: pMouse.containsMouse
                            }

                            Rectangle {
                                visible: !!modelData.has_pin
                                anchors.right: parent.right
                                anchors.bottom: parent.bottom
                                width: 24
                                height: 24
                                radius: 12
                                color: Theme.glassStrong
                                border.width: 1
                                border.color: Theme.borderGold

                                Text {
                                    anchors.centerIn: parent
                                    text: "PIN"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 8
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                            }
                        }

                        Text {
                            width: parent.width
                            horizontalAlignment: Text.AlignHCenter
                            text: modelData.name || "Profile"
                            font.family: Theme.fontSans
                            font.pixelSize: 15
                            font.weight: Font.Bold
                            color: Theme.text
                            elide: Text.ElideRight
                        }

                        Rectangle {
                            visible: !!modelData.is_kids
                            anchors.horizontalCenter: parent.horizontalCenter
                            height: 20
                            width: kidsTxt.implicitWidth + 14
                            radius: 10
                            color: Qt.rgba(0.22, 0.74, 0.97, 0.16)
                            border.width: 1
                            border.color: Qt.rgba(0.22, 0.74, 0.97, 0.42)

                            Text {
                                id: kidsTxt
                                anchors.centerIn: parent
                                text: "KIDS"
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: "#0284C7"
                            }
                        }
                    }

                    MouseArea {
                        id: pMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            if (pickerPage.editMode) {
                                pickerPage.pendingDeleteId = 0;
                                pickerPage.editingProfileId = modelData.id || 0;
                                pickerPage.editingHasPin = !!modelData.has_pin;
                                pickerPage.editingClearPin = false;
                                newProfName.text = modelData.name || "";
                                newProfPin.text = "";
                                newProfKids.checked = !!modelData.is_kids;
                                pickerPage.selectedAvatarId = modelData.avatar_id || "gold_crown";
                                pickerPage.modalOpen = true;
                                newProfName.forceActiveFocus();
                            } else {
                                App.selectProfile(modelData.id, !!modelData.has_pin);
                            }
                        }
                    }

                    // Edit pill bottom-center in Manage Mode
                    Rectangle {
                        visible: pickerPage.editMode
                        anchors.horizontalCenter: parent.horizontalCenter
                        anchors.bottom: parent.bottom
                        anchors.bottomMargin: 8
                        width: 68
                        height: 22
                        radius: 11
                        color: Theme.glassStrong
                        border.width: 1
                        border.color: Theme.borderGold

                        Text {
                            anchors.centerIn: parent
                            text: "Edit"
                            font.family: Theme.fontSans
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            color: Theme.goldBright
                        }
                    }

                    // Active tag top-left when not in Manage Mode
                    Rectangle {
                        visible: !pickerPage.editMode && isCurrent
                        anchors.left: parent.left
                        anchors.top: parent.top
                        anchors.margins: 8
                        width: actTxt.implicitWidth + 12
                        height: 20
                        radius: 10
                        color: Theme.glassStrong
                        border.width: 1
                        border.color: Theme.borderGold

                        Text {
                            id: actTxt
                            anchors.centerIn: parent
                            text: "ACTIVE"
                            font.family: Theme.fontMono
                            font.pixelSize: 9
                            font.weight: Font.Bold
                            color: Theme.goldBright
                        }
                    }

                    // 2-step Confirm Delete pill in Manage Mode
                    Rectangle {
                        visible: pickerPage.editMode && !modelData.is_default
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.margins: 8
                        width: pickerPage.pendingDeleteId === modelData.id ? 74 : 26
                        height: 26
                        radius: 13
                        color: Theme.dangerRed
                        Behavior on width { NumberAnimation { duration: 120 } }

                        AuroraIcon {
                            visible: pickerPage.pendingDeleteId !== modelData.id
                            anchors.centerIn: parent
                            name: "close"
                            iconSize: 12
                            color: "#FFFFFF"
                        }
                        Text {
                            visible: pickerPage.pendingDeleteId === modelData.id
                            anchors.centerIn: parent
                            text: "Confirm?"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: "#FFFFFF"
                        }

                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: {
                                if (pickerPage.pendingDeleteId === modelData.id) {
                                    pickerPage.pendingDeleteId = 0;
                                    App.deleteProfile(modelData.id);
                                } else {
                                    pickerPage.pendingDeleteId = modelData.id;
                                }
                            }
                        }
                    }
                }
            }

            // Create new profile glass tile
            GlassPanel {
                visible: App.profiles.length < 6
                width: 174
                height: 204
                panelRadius: 20
                highlighted: addMouse.containsMouse
                interactiveLift: true

                Column {
                    anchors.centerIn: parent
                    spacing: 10

                    GlassPanel {
                        anchors.horizontalCenter: parent.horizontalCenter
                        width: 74
                        height: 74
                        panelRadius: 22
                        strong: true
                        accentRim: true

                        AuroraIcon {
                            anchors.centerIn: parent
                            name: "plus"
                            iconSize: 28
                            color: Theme.goldBright
                        }
                    }

                    Text {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: "Add Profile"
                        font.family: Theme.fontSans
                        font.pixelSize: 14
                        font.weight: Font.Bold
                        color: Theme.textSub
                    }
                }

                MouseArea {
                    id: addMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        pickerPage.pendingDeleteId = 0;
                        pickerPage.editingProfileId = 0;
                        pickerPage.editingHasPin = false;
                        pickerPage.editingClearPin = false;
                        newProfName.text = "";
                        newProfPin.text = "";
                        newProfKids.checked = false;
                        pickerPage.selectedAvatarId = "gold_crown";
                        pickerPage.modalOpen = true;
                        newProfName.forceActiveFocus();
                    }
                }
            }
        }

            Flow {
                Layout.alignment: Qt.AlignHCenter
                Layout.fillWidth: true
                spacing: 12

                GoldButton {
                    visible: !!(App.activeProfile && (App.activeProfile.id || 0) > 0)
                    text: "Continue as " + ((App.activeProfile && App.activeProfile.name) || "Viewer")
                    iconName: "arrow_left"
                    variant: "gold"
                    compact: true
                    onClicked: {
                        pickerPage.editMode = false;
                        pickerPage.pendingDeleteId = 0;
                        App.cancelProfileSwitch();
                    }
                }

                GoldButton {
                    text: pickerPage.editMode ? "Done Managing" : "Manage Profiles"
                    variant: "glass"
                    compact: true
                    onClicked: {
                        pickerPage.pendingDeleteId = 0;
                        pickerPage.editMode = !pickerPage.editMode;
                    }
                }

                GoldButton {
                    text: "Sign Out"
                    variant: "danger"
                    compact: true
                    onClicked: App.logout()
                }
            }
        }
    }

    SmoothScrollBehavior {
        target: pickerFlick
    }

    // PIN verification popup
    Item {
        id: pinPopup
        visible: false
        anchors.fill: parent
        z: 50

        Rectangle {
            anchors.fill: parent
            color: Theme.dark ? Qt.rgba(0, 0, 0, 0.72) : Qt.rgba(0.07, 0.09, 0.16, 0.36)
            MouseArea { anchors.fill: parent; onClicked: pinPopup.visible = false }
        }

        GlassPanel {
            anchors.centerIn: parent
            width: 350
            height: 228
            panelRadius: 22
            strong: true
            accentRim: true
            MouseArea { anchors.fill: parent }

            ColumnLayout {
                anchors.fill: parent
                anchors.margins: 22
                spacing: 12

                Text {
                    text: "Enter PIN for " + pickerPage.pinTargetName
                    font.family: Theme.fontSans
                    font.pixelSize: 16
                    font.weight: Font.Bold
                    color: Theme.text
                }

                TextField {
                    id: pinInput
                    Layout.fillWidth: true
                    Layout.preferredHeight: 44
                    echoMode: TextInput.Password
                    maximumLength: 4
                    placeholderText: "4-digit PIN"
                    placeholderTextColor: Theme.muted
                    font.family: Theme.fontMono
                    font.pixelSize: 18
                    horizontalAlignment: Text.AlignHCenter
                    color: Theme.text
                    background: Rectangle {
                        radius: 12
                        color: Theme.glass
                        border.width: 1
                        border.color: Theme.borderGold
                    }
                    Keys.onReturnPressed: pinVerifyBtn.clicked()
                    Keys.onEnterPressed: pinVerifyBtn.clicked()
                }

                Text {
                    visible: pickerPage.pinErrText !== ""
                    text: pickerPage.pinErrText
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    color: Theme.dangerRed
                }

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 8
                    GoldButton {
                        Layout.fillWidth: true
                        text: "Cancel"
                        variant: "glass"
                        compact: true
                        onClicked: pinPopup.visible = false
                    }
                    GoldButton {
                        id: pinVerifyBtn
                        Layout.fillWidth: true
                        text: "Unlock"
                        compact: true
                        onClicked: {
                            pinPopup.visible = false;
                            App.selectProfile(pickerPage.pinTargetId, true, pinInput.text);
                        }
                    }
                }
            }
        }
    }

    // Create / Edit profile dialog with avatar selector
    Item {
        visible: pickerPage.modalOpen
        anchors.fill: parent
        z: 50

        Rectangle {
            anchors.fill: parent
            color: Theme.dark ? Qt.rgba(0, 0, 0, 0.72) : Qt.rgba(0.07, 0.09, 0.16, 0.36)
            MouseArea { anchors.fill: parent; onClicked: pickerPage.modalOpen = false }
        }

        GlassPanel {
            anchors.centerIn: parent
            width: 410
            height: (pickerPage.editingProfileId > 0 && pickerPage.editingHasPin) ? 404 : 368
            panelRadius: 22
            strong: true
            accentRim: true
            MouseArea { anchors.fill: parent }

            ColumnLayout {
                anchors.fill: parent
                anchors.margins: 22
                spacing: 12

                Text {
                    text: pickerPage.editingProfileId > 0 ? "Edit AuroraPlay Profile" : "New AuroraPlay Profile"
                    font.family: Theme.fontSans
                    font.pixelSize: 18
                    font.weight: Font.Bold
                    color: Theme.text
                }

                Row {
                    Layout.alignment: Qt.AlignHCenter
                    spacing: 10
                    Repeater {
                        model: pickerPage.avatarOptions
                        delegate: Item {
                            width: 44
                            height: 44
                            ProfileAvatarBadge {
                                anchors.centerIn: parent
                                badgeSize: 42
                                avatarId: modelData
                                profileName: newProfName.text || "A"
                                highlighted: pickerPage.selectedAvatarId === modelData
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: pickerPage.selectedAvatarId = modelData
                            }
                        }
                    }
                }

                TextField {
                    id: newProfName
                    Layout.fillWidth: true
                    Layout.preferredHeight: 42
                    placeholderText: "Profile name (e.g. Family, Kids)"
                    placeholderTextColor: Theme.muted
                    font.family: Theme.fontSans
                    font.pixelSize: 13
                    color: Theme.text
                    leftPadding: 12
                    background: Rectangle {
                        radius: 12
                        color: Theme.glass
                        border.width: 1
                        border.color: Theme.border
                    }
                }

                TextField {
                    id: newProfPin
                    Layout.fillWidth: true
                    Layout.preferredHeight: 42
                    maximumLength: 4
                    echoMode: TextInput.Password
                    placeholderText: pickerPage.editingProfileId > 0 ? "Set new 4-digit PIN (leave blank to keep)" : "Optional 4-digit lock PIN"
                    placeholderTextColor: Theme.muted
                    font.family: Theme.fontMono
                    font.pixelSize: 13
                    color: Theme.text
                    leftPadding: 12
                    background: Rectangle {
                        radius: 12
                        color: Theme.glass
                        border.width: 1
                        border.color: Theme.border
                    }
                }

                CheckBox {
                    visible: pickerPage.editingProfileId > 0 && pickerPage.editingHasPin
                    id: clearPinCheck
                    checked: pickerPage.editingClearPin
                    onToggled: pickerPage.editingClearPin = checked
                    text: "Remove existing profile PIN lock"
                    contentItem: Text {
                        leftPadding: clearPinCheck.indicator.width + 8
                        text: clearPinCheck.text
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.textSub
                        verticalAlignment: Text.AlignVCenter
                    }
                }

                CheckBox {
                    id: newProfKids
                    text: "Kids Safe Mode (Animation & Family filter)"
                    contentItem: Text {
                        leftPadding: newProfKids.indicator.width + 8
                        text: newProfKids.text
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.textSub
                        verticalAlignment: Text.AlignVCenter
                    }
                }

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 8
                    GoldButton {
                        Layout.fillWidth: true
                        text: "Cancel"
                        variant: "glass"
                        compact: true
                        onClicked: pickerPage.modalOpen = false
                    }
                    GoldButton {
                        Layout.fillWidth: true
                        text: pickerPage.editingProfileId > 0 ? "Save Changes" : "Create"
                        compact: true
                        onClicked: {
                            var nm = newProfName.text.trim();
                            if (nm.length === 0) return;
                            if (pickerPage.editingProfileId > 0) {
                                App.updateProfile(
                                    pickerPage.editingProfileId,
                                    nm,
                                    pickerPage.selectedAvatarId,
                                    newProfPin.text.trim(),
                                    pickerPage.editingClearPin,
                                    newProfKids.checked
                                );
                            } else {
                                App.createProfile(nm, pickerPage.selectedAvatarId, newProfPin.text.trim(), newProfKids.checked);
                            }
                            pickerPage.modalOpen = false;
                        }
                    }
                }
            }
        }
    }
}
