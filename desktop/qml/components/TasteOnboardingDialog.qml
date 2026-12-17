import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: onbDlg
    property var controller: App.music
    property int step: 0 // 0=languages, 1=artists
    property var availableLangs: ["Hindi", "Malayalam", "Tamil", "English", "Telugu", "Punjabi", "Kannada", "Korean"]
    property var selectedLangs: ["Hindi", "Malayalam"]
    property var selectedArtists: [] // array of artist maps { id, name, image_url, language }

    visible: !!(controller && controller.onboardingDialogOpen)
    anchors.fill: parent
    z: 95

    function isLangSelected(lang) {
        var low = lang.toLowerCase();
        for (var i = 0; i < selectedLangs.length; ++i) {
            if (selectedLangs[i].toLowerCase() === low) return true;
        }
        return false;
    }

    function toggleLang(lang) {
        var low = lang.toLowerCase();
        var next = [];
        var found = false;
        for (var i = 0; i < selectedLangs.length; ++i) {
            if (selectedLangs[i].toLowerCase() === low) found = true;
            else next.push(selectedLangs[i]);
        }
        if (!found) next.push(lang);
        if (next.length === 0) return;
        selectedLangs = next;
    }

    function isArtistSelected(id) {
        for (var i = 0; i < selectedArtists.length; ++i) {
            if (selectedArtists[i].id === id) return true;
        }
        return false;
    }

    function toggleArtist(ar) {
        if (!ar || !ar.id) return;
        var next = [];
        var removed = false;
        for (var i = 0; i < selectedArtists.length; ++i) {
            if (selectedArtists[i].id === ar.id) removed = true;
            else next.push(selectedArtists[i]);
        }
        if (!removed) next.push(ar);
        selectedArtists = next;
        if (controller && step === 1) {
            refreshArtistsCatalog();
        }
    }

    function seedIdsList() {
        var out = [];
        for (var i = 0; i < selectedArtists.length && i < 3; ++i) {
            out.push(selectedArtists[i].id);
        }
        return out;
    }

    function refreshArtistsCatalog() {
        if (!controller) return;
        var lowerLangs = [];
        for (var i = 0; i < selectedLangs.length; ++i) lowerLangs.push(selectedLangs[i].toLowerCase());
        controller.loadOnboardingCatalog(lowerLangs, artistSearchBox.text.trim(), seedIdsList());
    }

    onVisibleChanged: {
        if (visible && controller) {
            step = 0;
            artistSearchBox.text = "";
            if (controller.onboardingSavedLanguages && controller.onboardingSavedLanguages.length > 0) {
                selectedLangs = controller.onboardingSavedLanguages.slice();
            }
            if (controller.onboardingSavedArtists && controller.onboardingSavedArtists.length > 0) {
                selectedArtists = controller.onboardingSavedArtists.slice();
            } else {
                selectedArtists = [];
            }
        }
    }

    Connections {
        target: controller
        function onOnboardingChanged() {
            if (onbDlg.visible && onbDlg.selectedArtists.length === 0 && controller.onboardingSavedArtists && controller.onboardingSavedArtists.length > 0) {
                onbDlg.selectedArtists = controller.onboardingSavedArtists.slice();
            }
            if (onbDlg.visible && controller.onboardingSavedLanguages && controller.onboardingSavedLanguages.length > 0 && onbDlg.step === 0) {
                onbDlg.selectedLangs = controller.onboardingSavedLanguages.slice();
            }
        }
    }

    Timer {
        id: searchDebounce
        interval: 220
        repeat: false
        onTriggered: onbDlg.refreshArtistsCatalog()
    }

    // Dim backdrop absorbing background wheel/clicks
    Rectangle {
        anchors.fill: parent
        color: Theme.dark ? Qt.rgba(0.02, 0.03, 0.05, 0.78) : Qt.rgba(0.08, 0.09, 0.12, 0.45)
        MouseArea {
            anchors.fill: parent
            acceptedButtons: Qt.AllButtons
            onWheel: function(w) { w.accepted = true; }
        }
    }

    GlassPanel {
        anchors.centerIn: parent
        width: Math.min(720, onbDlg.width - 48)
        height: Math.min(620, onbDlg.height - 48)
        panelRadius: 24
        strong: true
        accentRim: true

        ColumnLayout {
            anchors.fill: parent
            anchors.margins: 24
            spacing: 16

            // Header
            RowLayout {
                Layout.fillWidth: true
                spacing: 12
                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: 3
                    Row {
                        spacing: 6
                        AuroraIcon {
                            anchors.verticalCenter: parent.verticalCenter
                            name: "sparkles"
                            iconSize: 12
                            color: Theme.goldBright
                        }
                        Text {
                            anchors.verticalCenter: parent.verticalCenter
                            text: "PERSONALIZE YOUR TASTE"
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            font.letterSpacing: 1.0
                            color: Theme.goldBright
                        }
                    }
                    Text {
                        text: onbDlg.step === 0 ? "Choose your favorite music languages" : "Pick 3 or more favorite artists"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        text: onbDlg.step === 0
                              ? "Seeds Daily Mixes and personalized Search Radio from your first play."
                              : "Similar artists unlock dynamically as you pick."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.textSub
                    }
                }
                GoldButton {
                    iconName: "close"
                    iconOnly: true
                    variant: "glass"
                    compact: true
                    onClicked: controller.submitOnboarding(onbDlg.selectedLangs, [], true)
                }
            }

            // Step 0: Languages
            Flow {
                visible: onbDlg.step === 0
                Layout.fillWidth: true
                Layout.fillHeight: true
                spacing: 10

                Repeater {
                    model: onbDlg.availableLangs
                    delegate: GoldButton {
                        readonly property bool picked: onbDlg.isLangSelected(modelData)
                        text: modelData
                        iconName: picked ? "check" : ""
                        variant: picked ? "gold" : "glass"
                        onClicked: onbDlg.toggleLang(modelData)
                    }
                }
            }

            // Step 1: Artists Search + Grid
            ColumnLayout {
                visible: onbDlg.step === 1
                Layout.fillWidth: true
                Layout.fillHeight: true
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 10
                    GlassPanel {
                        Layout.fillWidth: true
                        Layout.preferredHeight: 38
                        panelRadius: 19
                        lightweight: true
                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 14
                            anchors.rightMargin: 14
                            spacing: 8
                            AuroraIcon {
                                name: "search"
                                iconSize: 14
                                color: Theme.gold
                                Layout.preferredWidth: 14
                                Layout.preferredHeight: 14
                            }
                            TextField {
                                id: artistSearchBox
                                Layout.fillWidth: true
                                placeholderText: "Search artist (Arijit, Sushin Shyam, Anirudh, Weeknd...)"
                                color: Theme.text
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                background: Item {}
                                onTextChanged: searchDebounce.restart()
                            }
                        }
                    }
                    BusyIndicator {
                        visible: !!(controller && controller.onboardingLoading)
                        running: visible
                        Layout.preferredWidth: 26
                        Layout.preferredHeight: 26
                    }
                }

                ScrollView {
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    clip: true
                    contentWidth: availableWidth

                    Flow {
                        width: parent.width - 6
                        spacing: 10

                        Repeater {
                            model: controller ? controller.onboardingCatalog : []
                            delegate: GlassPanel {
                                readonly property bool picked: onbDlg.isArtistSelected(modelData.id)
                                width: 124
                                height: 126
                                panelRadius: 14
                                accentRim: picked || arHover.containsMouse
                                lightweight: true

                                Rectangle {
                                    anchors.fill: parent
                                    radius: 14
                                    visible: parent.picked
                                    color: Qt.rgba(0.83, 0.69, 0.22, 0.14)
                                }

                                MouseArea {
                                    id: arHover
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: onbDlg.toggleArtist(modelData)
                                }

                                ColumnLayout {
                                    anchors.fill: parent
                                    anchors.margins: 8
                                    spacing: 6

                                    Item {
                                        Layout.alignment: Qt.AlignHCenter
                                        implicitWidth: 62
                                        implicitHeight: 62
                                        Layout.preferredWidth: 62
                                        Layout.preferredHeight: 62
                                        Rectangle {
                                            anchors.fill: parent
                                            radius: 31
                                            clip: true
                                            color: Theme.glassStrong
                                            border.width: picked ? 2 : 1
                                            border.color: picked ? Theme.goldBright : Theme.borderSoft
                                            Image {
                                                anchors.fill: parent
                                                source: modelData.image_url ? App.thumbSource(modelData.image_url) : ""
                                                fillMode: Image.PreserveAspectCrop
                                                asynchronous: true
                                            }
                                            Text {
                                                anchors.centerIn: parent
                                                visible: !modelData.image_url
                                                text: (modelData.name || "?").slice(0, 1)
                                                font.pixelSize: 22
                                                font.weight: Font.Black
                                                color: Theme.goldBright
                                            }
                                        }
                                        Rectangle {
                                            visible: picked
                                            anchors.right: parent.right
                                            anchors.bottom: parent.bottom
                                            width: 20
                                            height: 20
                                            radius: 10
                                            color: Theme.goldBright
                                            AuroraIcon {
                                                anchors.centerIn: parent
                                                name: "check"
                                                iconSize: 11
                                                color: Theme.ctaInk
                                            }
                                        }
                                    }

                                    Text {
                                        Layout.fillWidth: true
                                        horizontalAlignment: Text.AlignHCenter
                                        text: modelData.name || ""
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        font.weight: Font.Bold
                                        color: Theme.text
                                        elide: Text.ElideRight
                                    }

                                    Text {
                                        Layout.fillWidth: true
                                        horizontalAlignment: Text.AlignHCenter
                                        visible: !!(modelData.reason || modelData.subtitle)
                                        text: modelData.reason || modelData.subtitle || ""
                                        font.family: Theme.fontSans
                                        font.pixelSize: 9
                                        color: modelData.reason ? Theme.goldBright : Theme.muted
                                        elide: Text.ElideRight
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Footer Actions
            RowLayout {
                Layout.fillWidth: true
                spacing: 10

                GoldButton {
                    text: "Skip for now"
                    variant: "glass"
                    onClicked: controller.submitOnboarding(onbDlg.selectedLangs, [], true)
                }

                Item { Layout.fillWidth: true }

                GoldButton {
                    visible: onbDlg.step === 1
                    text: "Back"
                    variant: "glass"
                    onClicked: onbDlg.step = 0
                }

                GoldButton {
                    visible: onbDlg.step === 0
                    text: "Next: Pick Artists (" + onbDlg.selectedLangs.length + ")"
                    variant: "gold"
                    onClicked: {
                        onbDlg.step = 1;
                        onbDlg.refreshArtistsCatalog();
                    }
                }

                GoldButton {
                    visible: onbDlg.step === 1
                    enabledBtn: onbDlg.selectedArtists.length >= 3
                    text: onbDlg.selectedArtists.length < 3
                          ? ("Pick " + (3 - onbDlg.selectedArtists.length) + " more")
                          : ("Finish & Build Mixes (" + onbDlg.selectedArtists.length + ")")
                    variant: "gold"
                    onClicked: controller.submitOnboarding(onbDlg.selectedLangs, onbDlg.selectedArtists, false)
                }
            }
        }
    }
}
