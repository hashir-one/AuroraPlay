import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

// Android-matched Auth Screen (no server URL box — endpoint locked cleanly to oracle.hxdev.in)
Item {
    id: loginPage
    property bool isRegisterMode: false
    property bool showPassword: false
    property string localError: ""

    readonly property string displayedError: localError !== "" ? localError : App.authError

    function submitAuth() {
        if (App.authBusy) return;
        localError = "";
        if (isRegisterMode && passInput.text !== confirmPassInput.text) {
            localError = "Passwords do not match";
            return;
        }
        if (isRegisterMode) {
            App.registerAccount(userInput.text, passInput.text, displayInput.text);
        } else {
            App.login(userInput.text, passInput.text);
        }
    }

    function switchMode(register) {
        isRegisterMode = register;
        localError = "";
        App.clearAuthError();
    }

    Flickable {
        anchors.fill: parent
        contentHeight: Math.max(height, centerBox.height + 64)
        clip: true

        Item {
            width: parent.width
            height: parent.parent.contentHeight

            GlassPanel {
                id: centerBox
                anchors.centerIn: parent
                width: Math.min(450, parent.width - 40)
                height: cardCol.implicitHeight + 56
                panelRadius: 26
                strong: true
                accentRim: true

                ColumnLayout {
                    id: cardCol
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.leftMargin: 28
                    anchors.rightMargin: 28
                    anchors.topMargin: 28
                    spacing: 14

                    // Framed Aurora Glass Crest Medallion + Wordmark (matching LoginScreen.kt)
                    GlassPanel {
                        Layout.alignment: Qt.AlignHCenter
                        width: 78
                        height: 78
                        panelRadius: 24
                        strong: true
                        accentRim: true

                        AuroraCrest {
                            anchors.centerIn: parent
                            emblemSize: 56
                            animatedSheen: true
                        }
                    }

                    Column {
                        Layout.fillWidth: true
                        spacing: 4

                        AuroraWordmark {
                            anchors.horizontalCenter: parent.horizontalCenter
                            fontSize: 25
                            letterSpacing: 0.8
                        }

                        Text {
                            anchors.horizontalCenter: parent.horizontalCenter
                            text: loginPage.isRegisterMode ? "Create your viewer account" : "Sign in to start watching"
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            color: Theme.muted
                        }
                    }

                    // Mode switcher pill track (Sign In | Register)
                    GlassPanel {
                        visible: App.signupEnabled
                        Layout.fillWidth: true
                        height: 46
                        panelRadius: 15

                        RowLayout {
                            anchors.fill: parent
                            anchors.margins: 4
                            spacing: 4

                            GoldButton {
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                text: "Sign In"
                                variant: !loginPage.isRegisterMode ? "gold" : "glass"
                                compact: true
                                onClicked: loginPage.switchMode(false)
                            }

                            GoldButton {
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                text: "Register"
                                variant: loginPage.isRegisterMode ? "gold" : "glass"
                                compact: true
                                onClicked: loginPage.switchMode(true)
                            }
                        }
                    }

                    // Display name (Register mode only)
                    Column {
                        visible: loginPage.isRegisterMode
                        Layout.fillWidth: true
                        spacing: 6

                        Text {
                            text: "NAME"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.muted
                        }

                        TextField {
                            id: displayInput
                            width: parent.width
                            height: 42
                            placeholderText: "Your display name"
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            color: Theme.text
                            placeholderTextColor: Theme.muted
                            selectByMouse: true
                            leftPadding: 14
                            rightPadding: 14
                            background: Rectangle {
                                radius: 13
                                color: Theme.glass
                                border.width: 1
                                border.color: displayInput.activeFocus ? Theme.borderGold : Theme.border
                                Behavior on border.color { ColorAnimation { duration: 150 } }
                            }
                        }
                    }

                    // Username
                    Column {
                        Layout.fillWidth: true
                        spacing: 6

                        Text {
                            text: loginPage.isRegisterMode ? "USERNAME" : "USERNAME (OR BLANK WITH OWNER KEY)"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.muted
                        }

                        TextField {
                            id: userInput
                            width: parent.width
                            height: 42
                            placeholderText: loginPage.isRegisterMode ? "Choose a username (3+ chars)" : "Enter your username"
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            color: Theme.text
                            placeholderTextColor: Theme.muted
                            selectByMouse: true
                            leftPadding: 14
                            rightPadding: 14
                            background: Rectangle {
                                radius: 13
                                color: Theme.glass
                                border.width: 1
                                border.color: userInput.activeFocus ? Theme.borderGold : Theme.border
                                Behavior on border.color { ColorAnimation { duration: 150 } }
                            }
                        }
                    }

                    // Password with show/hide eye toggle
                    Column {
                        Layout.fillWidth: true
                        spacing: 6

                        Text {
                            text: "PASSWORD / ACCESS KEY"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.muted
                        }

                        Item {
                            width: parent.width
                            height: 42

                            TextField {
                                id: passInput
                                anchors.fill: parent
                                echoMode: loginPage.showPassword ? TextInput.Normal : TextInput.Password
                                placeholderText: loginPage.isRegisterMode ? "Create password (min 4 chars)" : "Enter your password"
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                color: Theme.text
                                placeholderTextColor: Theme.muted
                                selectByMouse: true
                                leftPadding: 14
                                rightPadding: 54
                                Keys.onReturnPressed: if (!loginPage.isRegisterMode) loginPage.submitAuth()
                                Keys.onEnterPressed: if (!loginPage.isRegisterMode) loginPage.submitAuth()
                                background: Rectangle {
                                    radius: 13
                                    color: Theme.glass
                                    border.width: 1
                                    border.color: passInput.activeFocus ? Theme.borderGold : Theme.border
                                    Behavior on border.color { ColorAnimation { duration: 150 } }
                                }
                            }

                            Rectangle {
                                anchors.right: parent.right
                                anchors.rightMargin: 8
                                anchors.verticalCenter: parent.verticalCenter
                                width: 42
                                height: 26
                                radius: 8
                                color: eyeMouse.containsMouse ? Theme.glassHover : Theme.glassStrong
                                border.width: 1
                                border.color: Theme.borderSoft

                                Text {
                                    anchors.centerIn: parent
                                    text: loginPage.showPassword ? "Hide" : "Show"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }

                                MouseArea {
                                    id: eyeMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: loginPage.showPassword = !loginPage.showPassword
                                }
                            }
                        }
                    }

                    // Confirm password (Register mode only)
                    Column {
                        visible: loginPage.isRegisterMode
                        Layout.fillWidth: true
                        spacing: 6

                        Text {
                            text: "CONFIRM PASSWORD"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.muted
                        }

                        TextField {
                            id: confirmPassInput
                            width: parent.width
                            height: 42
                            echoMode: loginPage.showPassword ? TextInput.Normal : TextInput.Password
                            placeholderText: "Re-enter password"
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            color: Theme.text
                            placeholderTextColor: Theme.muted
                            selectByMouse: true
                            leftPadding: 14
                            rightPadding: 14
                            Keys.onReturnPressed: loginPage.submitAuth()
                            Keys.onEnterPressed: loginPage.submitAuth()
                            background: Rectangle {
                                radius: 13
                                color: Theme.glass
                                border.width: 1
                                border.color: confirmPassInput.activeFocus ? Theme.borderGold : Theme.border
                                Behavior on border.color { ColorAnimation { duration: 150 } }
                            }
                        }
                    }

                    // Error banner
                    Rectangle {
                        visible: loginPage.displayedError !== ""
                        Layout.fillWidth: true
                        implicitHeight: errTxt.implicitHeight + 18
                        Layout.preferredHeight: implicitHeight
                        radius: 12
                        color: Qt.rgba(0.86, 0.15, 0.15, 0.13)
                        border.width: 1
                        border.color: Qt.rgba(0.86, 0.15, 0.15, 0.45)

                        Text {
                            id: errTxt
                            anchors.fill: parent
                            anchors.margins: 9
                            text: loginPage.displayedError
                            wrapMode: Text.WordWrap
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.Medium
                            color: Theme.dangerRed
                        }
                    }

                    // Metallic Gold Primary Action CTA
                    GoldButton {
                        id: submitBtn
                        Layout.fillWidth: true
                        Layout.topMargin: 4
                        text: App.authBusy ? "Connecting..." : (loginPage.isRegisterMode ? "Create Account" : "Sign In")
                        enabledBtn: !App.authBusy
                        onClicked: loginPage.submitAuth()
                    }

                    // Bottom mode switcher link matching LoginScreen.kt
                    Item {
                        visible: App.signupEnabled
                        Layout.fillWidth: true
                        implicitHeight: 28
                        Layout.preferredHeight: 28

                        Text {
                            anchors.centerIn: parent
                            text: loginPage.isRegisterMode
                                  ? "Already have an account? Sign In"
                                  : "New to AuroraPlay? Create an account"
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            font.weight: Font.DemiBold
                            color: switchHover.containsMouse ? Theme.gold : Theme.goldBright
                        }

                        MouseArea {
                            id: switchHover
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: loginPage.switchMode(!loginPage.isRegisterMode)
                        }
                    }
                }
            }
        }
    }
}
