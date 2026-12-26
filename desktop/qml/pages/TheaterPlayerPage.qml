import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import AuroraPlayDesktop 1.0
import "../theme"
import "../components"

Item {
    id: theater
    property bool fullscreenActive: false
    property bool pipActive: false
    property bool theaterActive: true
    property bool drawerOpen: false
    property int drawerTab: 0 // 0 = Tracks & Info, 1 = Episodes, 2 = Watch Party, 3 = Saved
    property bool _applyingRemoteSync: false
    property bool _stoppingPlayback: false
    property int _bubbleSeq: 0
    property bool controlsVisible: true
    property bool controlsLocked: false
    property bool audioMenuOpen: false
    property bool subMenuOpen: false
    property bool overflowMenuOpen: false
    property bool hudEpisodesOpen: false
    property int hudSelectedSeason: 0

    readonly property var episodeSeasons: {
        var eps = (App.currentPlayback && App.currentPlayback.episodes) ? App.currentPlayback.episodes : [];
        var seen = {};
        var list = [];
        for (var i = 0; i < eps.length; ++i) {
            var s = Number(eps[i].season || 1);
            if (!seen[s]) {
                seen[s] = true;
                list.push(s);
            }
        }
        list.sort(function(a, b) { return a - b; });
        return list;
    }

    readonly property var hudVisibleEpisodes: {
        var eps = (App.currentPlayback && App.currentPlayback.episodes) ? App.currentPlayback.episodes : [];
        if (hudSelectedSeason <= 0) return eps;
        var out = [];
        for (var i = 0; i < eps.length; ++i) {
            if (Number(eps[i].season || 1) === hudSelectedSeason) out.push(eps[i]);
        }
        return out;
    }
    property string seekPulseText: ""
    property bool seekPulseRight: false
    property real seekPulseAlpha: 0.0
    property int _seekAccumSec: 0
    property string edgeMeterType: "" // "" | "brightness" | "volume"
    property string streamError: ""
    property bool skipIntroDismissed: false
    signal exitTheater()
    signal toggleFullscreen()
    signal togglePip()
    signal openShortcutsRequested()
    signal openJoinPartyRequested()

    function openPartyInspector() {
        drawerTab = 2;
        drawerOpen = true;
    }

    function hostCurrentParty() {
        if (!App.sync || !App.currentPlayback) return;
        var liveChId = (App.currentPlayback.is_live && App.currentPlayback.live_channel && App.currentPlayback.live_channel.channel_id)
                       ? String(App.currentPlayback.live_channel.channel_id)
                       : "";
        var hostLabel = (App.activeProfile && App.activeProfile.name)
                        ? App.activeProfile.name
                        : (App.displayName || "Host");
        App.sync.createWatchParty(
            App.currentPlayback.title || "Watch Party",
            App.currentPlayback.title_id || 0,
            App.currentPlayback.raw_stream_url || App.currentPlayback.playback_url || "",
            App.currentPlayback.is_live ? "live" : "movie",
            Math.round(mpv.position * 1000),
            !mpv.paused,
            App.currentPlayback.msg_id || 0,
            App.currentPlayback.subtitle || "",
            App.currentPlayback.poster_url || "",
            liveChId,
            hostLabel
        );
    }

    function switchCurrentMirror() {
        App.switchMirrorAndReload(mpv.position);
    }

    readonly property bool hasNextEpisode: !!(App.currentPlayback && App.currentPlayback.next_episode && App.currentPlayback.next_episode.best_file)
    readonly property bool hasEpisodes: !!(App.currentPlayback && App.currentPlayback.episodes && App.currentPlayback.episodes.length > 0)
    readonly property int activeEpisodeIndex: {
        var eps = (App.currentPlayback && App.currentPlayback.episodes) ? App.currentPlayback.episodes : [];
        var mid = Number((App.currentPlayback && App.currentPlayback.msg_id) || 0);
        if (mid <= 0) return -1;
        for (var i = 0; i < eps.length; ++i) {
            var bf = eps[i] && eps[i].best_file;
            if (bf && Number(bf.msg_id || 0) === mid) return i;
        }
        return -1;
    }
    readonly property var activeEpisodeObj: {
        var eps = (App.currentPlayback && App.currentPlayback.episodes) ? App.currentPlayback.episodes : [];
        var idx = activeEpisodeIndex;
        return (idx >= 0 && idx < eps.length) ? eps[idx] : null;
    }
    readonly property string activeEpisodeCode: {
        if (activeEpisodeObj) {
            var s = Number(activeEpisodeObj.season || 1);
            var e = Number(activeEpisodeObj.episode || 1);
            return "S" + String(s).padStart(2, '0') + "E" + String(e).padStart(2, '0');
        }
        var sub = String((App.currentPlayback && App.currentPlayback.subtitle) || "");
        var m = sub.match(/S\d+E\d+/i);
        return m ? m[0].toUpperCase() : "";
    }
    readonly property string activeEpisodeName: {
        if (activeEpisodeObj && activeEpisodeObj.name) return String(activeEpisodeObj.name);
        if (!activeEpisodeCode) {
            var sub = String((App.currentPlayback && App.currentPlayback.subtitle) || "");
            if (sub && sub !== (App.currentPlayback.quality_label || "")) return sub;
        }
        return "";
    }
    readonly property int remainingSec: mpv.duration > 1.0 ? Math.max(0, Math.round(mpv.duration - mpv.position)) : 9999
    readonly property bool showUpNextOverlay: hasNextEpisode && !App.currentPlayback.is_live && mpv.duration > 60 && remainingSec <= 20 && remainingSec >= 0
    readonly property bool showSkipIntro: !skipIntroDismissed && !App.currentPlayback.is_live && !controlsLocked && mpv.duration > 300 && mpv.position >= 12 && mpv.position <= 240

    readonly property bool partyCanControl: !App.sync || !App.sync.partyActive || App.sync.canControlPartyPlayback
    readonly property bool isPartyChatVisible: theater.theaterActive && !theater.fullscreenActive && !theater.pipActive && theater.drawerOpen && theater.drawerTab === 2 && !!(App.sync && App.sync.partyActive)

    onIsPartyChatVisibleChanged: {
        if (App.sync) {
            App.sync.setPartyChatOpen(isPartyChatVisible);
            if (isPartyChatVisible) {
                App.sync.markPartyChatRead();
            }
        }
    }

    onDrawerTabChanged: {
        if (drawerTab === 1 && activeEpisodeIndex >= 0) {
            Qt.callLater(function() {
                if (activeEpisodeIndex >= 0 && activeEpisodeIndex < drawerEpisodesList.count) {
                    drawerEpisodesList.positionViewAtIndex(activeEpisodeIndex, ListView.Center);
                }
            });
        } else if (drawerTab === 2 && partyChatList.count > 0) {
            Qt.callLater(function() {
                if (partyChatList.count > 0) partyChatList.positionViewAtEnd();
            });
        }
    }

    onRemainingSecChanged: {
        if (!App.currentPlayback.is_live && hasNextEpisode && mpv.duration > 60 && remainingSec <= 25 && remainingSec > 0) {
            App.prebufferNextEpisode();
        }
    }

    onShowSkipIntroChanged: {
        if (showSkipIntro) {
            skipIntroAutoHideTimer.restart();
        } else {
            skipIntroAutoHideTimer.stop();
        }
    }

    Timer {
        id: skipIntroAutoHideTimer
        interval: 18000
        onTriggered: theater.skipIntroDismissed = true
    }

    function playNextEpisodeNow() {
        if (!hasNextEpisode) return;
        if (App.sync && App.sync.partyActive && !App.sync.canControlPartyPlayback) {
            App.showToast("Only the Watch Party host can switch episodes");
            return;
        }
        var nxt = App.currentPlayback.next_episode;
        var nf = nxt.best_file;
        if (!nf || !nf.stream_url) return;
        var sNum = Number(nxt.season || 1);
        var eNum = Number(nxt.episode || 1);
        var ql = nf.quality_label || "";
        var sub = "S" + String(sNum).padStart(2, '0') + "E" + String(eNum).padStart(2, '0') +
                  (ql ? (" \u2022 " + ql) : "");
        if (App.sync && App.sync.partyActive && App.sync.canControlPartyPlayback) {
            App.sync.sendPartyMediaChange({
                title: App.currentPlayback.title || "",
                subtitle: sub,
                poster_url: App.currentPlayback.poster_url || "",
                title_id: App.currentPlayback.title_id || 0,
                msg_id: nf.msg_id || 0,
                live_channel_id: "",
                stream_url: nf.stream_url || "",
                media_type: "series",
                position_ms: 0,
                playing: true,
                speed: mpv.speed || 1.0
            });
        }
        App.playMedia(
            App.currentPlayback.title_id,
            nf.msg_id,
            App.currentPlayback.title,
            sub,
            nf.stream_url,
            nf.download_url,
            nf.file_name,
            nf.quality_label,
            App.currentPlayback.poster_url,
            0.0,
            App.currentPlayback.subtitles || []
        );
    }

    TextEdit {
        id: clipboardHelper
        visible: false
    }

    function copyTextToClipboard(str) {
        if (!str) return;
        clipboardHelper.text = str;
        clipboardHelper.selectAll();
        clipboardHelper.copy();
        App.showToast("Copied room code: " + str);
    }

    ListModel {
        id: floatingBubblesModel
    }

    function pushFloatingChatBubble(senderName, message, msgId) {
        var now = Date.now();
        if (msgId && msgId !== "") {
            for (var i = 0; i < floatingBubblesModel.count; ++i) {
                if (floatingBubblesModel.get(i).msgId === msgId) return;
            }
        }
        while (floatingBubblesModel.count >= 3) {
            floatingBubblesModel.remove(0);
        }
        _bubbleSeq += 1;
        floatingBubblesModel.append({
            uid: _bubbleSeq,
            msgId: String(msgId || ""),
            sender: String(senderName || "Guest"),
            message: String(message || ""),
            fading: false,
            expiresAt: now + 5000
        });
        floatingBubblePruneTimer.start();
    }

    Timer {
        id: floatingBubblePruneTimer
        interval: 250
        repeat: true
        onTriggered: {
            var now = Date.now();
            for (var i = floatingBubblesModel.count - 1; i >= 0; --i) {
                var item = floatingBubblesModel.get(i);
                if (now >= item.expiresAt) {
                    floatingBubblesModel.remove(i);
                } else if (!item.fading && now >= item.expiresAt - 350) {
                    floatingBubblesModel.setProperty(i, "fading", true);
                }
            }
            if (floatingBubblesModel.count === 0) {
                stop();
            }
        }
    }

    Timer {
        id: partyHeartbeatTimer
        interval: 8000
        repeat: true
        running: !!(App.sync && App.sync.partyActive && App.sync.isPartyHost && !mpv.paused && theater.theaterActive && !theater._stoppingPlayback)
        onTriggered: {
            if (App.sync && App.sync.partyActive && App.sync.isPartyHost && !mpv.paused && theater.theaterActive) {
                App.sync.sendPartyHeartbeat(Math.round(Math.max(0, mpv.position) * 1000), true, mpv.speed);
            }
        }
    }

    Timer {
        id: seekAccumResetTimer
        interval: 850
        onTriggered: theater._seekAccumSec = 0
    }

    Timer {
        id: edgeMeterHideTimer
        interval: 1150
        onTriggered: theater.edgeMeterType = ""
    }

    function performSeekStep(deltaSec) {
        if (App.currentPlayback.is_live) return;
        if (!theater.partyCanControl) {
            App.showToast("Only the Watch Party host can control playback");
            return;
        }
        controlsVisible = true;
        hudHideTimer.restart();
        if ((_seekAccumSec > 0 && deltaSec > 0) || (_seekAccumSec < 0 && deltaSec < 0)) {
            _seekAccumSec += Math.round(deltaSec);
        } else {
            _seekAccumSec = Math.round(deltaSec);
        }
        seekAccumResetTimer.restart();
        var nextSec = Math.max(0, mpv.duration > 0 ? Math.min(mpv.duration, mpv.position + deltaSec) : (mpv.position + deltaSec));
        mpv.seekRelative(deltaSec);
        if (App.sync && App.sync.partyActive && App.sync.canControlPartyPlayback && !theater._applyingRemoteSync && !theater._stoppingPlayback) {
            App.sync.sendPartyControl("seek", Math.round(nextSec * 1000), !mpv.paused, mpv.speed);
        }
        seekPulseRight = deltaSec > 0;
        seekPulseText = (_seekAccumSec > 0 ? "+" : "") + _seekAccumSec + "s";
        seekPulseAlpha = 1.0;
        pulseFadeAnim.restart();
    }

    function adjustBrightness(deltaPct) {
        mpv.setBrightness(mpv.brightness + deltaPct);
        edgeMeterType = "brightness";
        edgeMeterHideTimer.restart();
    }

    function adjustVolume(deltaVol) {
        var nextVol = Math.max(0, Math.min(150, mpv.volume + deltaVol));
        mpv.setVolume(nextVol);
        App.volume = nextVol;
        edgeMeterType = "volume";
        edgeMeterHideTimer.restart();
    }

    function triggerSeekPulse(deltaSec, onRight) {
        seekPulseText = (deltaSec > 0 ? "+" : "") + deltaSec + "s";
        seekPulseRight = onRight;
        seekPulseAlpha = 1.0;
        pulseFadeAnim.restart();
    }

    function startPlayback(pb) {
        if (!pb || !pb.playback_url) return;
        _stoppingPlayback = false;
        streamError = "";
        skipIntroDismissed = false;
        skipIntroAutoHideTimer.stop();
        _seekAccumSec = 0;
        edgeMeterType = "";
        if (App.sync && App.sync.partyActive) {
            theater._applyingRemoteSync = true;
            remoteSyncGuardTimer.restart();
            mpv.setSpeed(pb.initial_speed || 1.0);
        }
        mpv.setVolume(App.volume);
        mpv.loadMedia(
            pb.playback_url,
            pb.resume_sec || 0.0,
            pb.subtitles || [],
            pb.user_agent || "",
            pb.referrer || "",
            !!pb.is_live,
            !!pb.initial_paused
        );
        controlsVisible = true;
        hudHideTimer.restart();
        theater.forceActiveFocus();
    }

    function stopPlaybackOnly() {
        _stoppingPlayback = true;
        streamError = "";
        skipIntroDismissed = false;
        skipIntroAutoHideTimer.stop();
        _seekAccumSec = 0;
        edgeMeterType = "";
        controlsLocked = false;
        audioMenuOpen = false;
        subMenuOpen = false;
        overflowMenuOpen = false;
        hudHideTimer.stop();
        singleClickTimer.stop();
        gestureArea.waitingDoubleClick = false;
        seekScrubTimer.stop();
        seekScrubTimer.pendingSec = -1;
        remoteSyncGuardTimer.stop();
        theater._applyingRemoteSync = false;
        partyHeartbeatTimer.stop();
        floatingBubblePruneTimer.stop();
        floatingBubblesModel.clear();
        if (App.sync) {
            App.sync.setPartyChatOpen(false);
        }
        mpv.stopMedia();
        _stoppingPlayback = false;
    }

    function pauseForMusic() {
        if (!mpv.paused) {
            mpv.setPaused(true);
        }
    }

    function stopAndLeave() {
        stopPlaybackOnly();
        if (App.sync && App.sync.partyActive) {
            App.sync.leaveWatchParty();
        }
        exitTheater();
    }

    onVisibleChanged: {
        if (!visible) {
            stopPlaybackOnly();
        }
    }

    Connections {
        target: App
        function onTheaterRequested(pb) {
            theater.startPlayback(pb);
        }
    }

    Component.onCompleted: {
        if (App.currentPlayback && App.currentPlayback.playback_url) {
            startPlayback(App.currentPlayback);
        }
    }

    focus: true

    // Focus-resilient Theater keyboard shortcuts (keep working after slider drags, drawer clicks, etc.)
    Shortcut {
        sequences: ["Space", "K"]
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: {
            if (!theater.partyCanControl) {
                App.showToast("Only the Watch Party host can control playback");
                return;
            }
            mpv.togglePlayPause();
            theater.controlsVisible = true;
            hudHideTimer.restart();
        }
    }
    Shortcut {
        sequences: ["Left", "J"]
        enabled: theater.theaterActive && !theater.controlsLocked && !App.currentPlayback.is_live
        onActivated: theater.performSeekStep(-10)
    }
    Shortcut {
        sequences: ["Right", "L"]
        enabled: theater.theaterActive && !theater.controlsLocked && !App.currentPlayback.is_live
        onActivated: theater.performSeekStep(10)
    }
    Shortcut {
        sequence: "Up"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.adjustVolume(5)
    }
    Shortcut {
        sequence: "Down"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.adjustVolume(-5)
    }
    Shortcut {
        sequences: ["Shift+Up", "Alt+Up"]
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.adjustBrightness(5)
    }
    Shortcut {
        sequences: ["Shift+Down", "Alt+Down"]
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.adjustBrightness(-5)
    }
    Shortcut {
        sequence: "F"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.toggleFullscreen()
    }
    Shortcut {
        sequence: "M"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: {
            var nextV = mpv.volume > 0 ? 0 : (App.volume > 0 ? App.volume : 100);
            mpv.setVolume(nextV);
            theater.edgeMeterType = "volume";
            edgeMeterHideTimer.restart();
        }
    }
    Shortcut {
        sequence: "I"
        enabled: theater.theaterActive && !theater.fullscreenActive && !theater.pipActive
        onActivated: theater.drawerOpen = !theater.drawerOpen
    }
    Shortcut {
        sequence: "P"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.togglePip()
    }
    Shortcut {
        sequence: "Escape"
        enabled: theater.theaterActive && (theater.fullscreenActive || theater.audioMenuOpen || theater.subMenuOpen || theater.overflowMenuOpen)
        onActivated: {
            if (theater.audioMenuOpen || theater.subMenuOpen || theater.overflowMenuOpen) {
                theater.audioMenuOpen = false;
                theater.subMenuOpen = false;
                theater.overflowMenuOpen = false;
            } else if (theater.fullscreenActive) {
                theater.toggleFullscreen();
            }
        }
    }

    Timer {
        id: hudHideTimer
        interval: 3200
        onTriggered: {
            if (!mpv.paused && !audioMenuOpen && !subMenuOpen && !overflowMenuOpen) {
                theater.controlsVisible = false;
            }
        }
    }

    NumberAnimation {
        id: pulseFadeAnim
        target: theater
        property: "seekPulseAlpha"
        from: 1.0; to: 0.0
        duration: 720
        easing.type: Easing.OutCubic
    }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: (theater.fullscreenActive || !theater.drawerOpen) ? 0 : 8
        anchors.rightMargin: (theater.fullscreenActive || !theater.drawerOpen) ? 0 : 12
        anchors.topMargin: (theater.fullscreenActive || !theater.drawerOpen) ? 0 : 8
        anchors.bottomMargin: (theater.fullscreenActive || !theater.drawerOpen) ? 0 : 12
        spacing: (theater.fullscreenActive || !theater.drawerOpen) ? 0 : 12

        // Left / Main Theater Column
        ColumnLayout {
            Layout.fillWidth: true
            Layout.fillHeight: true
            spacing: 0

            // Embedded upright libmpv Cinema Viewport (edge-to-edge in Pure Cinema Mode)
            GlassPanel {
                id: playerFrame
                Layout.fillWidth: true
                Layout.fillHeight: true
                elevation: (theater.fullscreenActive || !theater.drawerOpen) ? "flat" : "elevated"
                panelRadius: (theater.fullscreenActive || !theater.drawerOpen) ? 0 : 18
                accentRim: !theater.fullscreenActive && theater.drawerOpen

                Item {
                    id: viewportHost
                    anchors.fill: parent
                    anchors.margins: (theater.fullscreenActive || !theater.drawerOpen) ? 0 : 4
                    clip: true

                    Rectangle {
                        anchors.fill: parent
                        radius: (theater.fullscreenActive || !theater.drawerOpen) ? 0 : 14
                        color: "#040508"
                    }

                    MpvVideoItem {
                        id: mpv
                        anchors.fill: parent
                        cornerRadius: (theater.fullscreenActive || theater.pipActive) ? 0 : 14
                        preferredAudioLang: App.prefAudioLang
                        preferredSubtitleLang: App.prefSubtitleLang
                        onProgressReportDue: function(posMs, durMs) { App.reportProgress(posMs, durMs); }
                        onPausedChanged: {
                            if (App.sync && App.sync.partyActive && App.sync.canControlPartyPlayback && !theater._applyingRemoteSync && !theater._stoppingPlayback && theater.theaterActive) {
                                App.sync.sendPartyControl(paused ? "pause" : "play", Math.round(position * 1000), !paused, speed);
                            }
                        }
                        onSpeedChanged: {
                            if (App.sync && App.sync.partyActive && App.sync.canControlPartyPlayback && !theater._applyingRemoteSync && !theater._stoppingPlayback && theater.theaterActive) {
                                App.sync.sendPartyControl("speed", Math.round(position * 1000), !paused, speed);
                            }
                        }
                        onPlaybackFinished: function(reachedEof, err) {
                            if (err !== "") {
                                theater.streamError = err;
                                theater.controlsLocked = false;
                                App.showToast("Playback error: " + err);
                            } else if (reachedEof && theater.hasNextEpisode) {
                                theater.playNextEpisodeNow();
                            }
                        }
                    }

                    Timer {
                        id: remoteSyncGuardTimer
                        interval: 1500
                        onTriggered: theater._applyingRemoteSync = false
                    }

                    Connections {
                        target: App.sync
                        function onPartyRemoteSyncEvent(ev) {
                            if (!ev) return;
                            var room = ev.room || ev;
                            var evType = String(ev.type || "state");
                            var evAction = String(ev.action || "");

                            if (evType === "media" || evAction === "media") {
                                var sender = ev.sender_name || room.host_name || "Host";
                                var newTid = Number(room.title_id || 0);
                                var newMid = Number(room.msg_id || 0);
                                var newCh = String(room.live_channel_id || "");
                                var curTid = Number(App.currentPlayback.title_id || 0);
                                var curMid = Number(App.currentPlayback.msg_id || 0);
                                var curCh = (App.currentPlayback.live_channel && App.currentPlayback.live_channel.channel_id)
                                            ? String(App.currentPlayback.live_channel.channel_id)
                                            : "";
                                if (newTid !== curTid || newMid !== curMid || newCh !== curCh) {
                                    App.showToast(sender + " switched to " + (room.title || "next video"));
                                    return;
                                }
                            }

                            var posMs = Number(room.position_ms || 0);
                            var playing = (room.playing !== undefined) ? !!room.playing : !mpv.paused;
                            var spd = Number(room.speed || 1.0);
                            if (spd <= 0.2) spd = 1.0;

                            theater._applyingRemoteSync = true;
                            remoteSyncGuardTimer.restart();

                            var targetSec = Math.max(0.0, posMs / 1000.0);
                            var isHeartbeat = (evType === "sync" || evAction === "heartbeat");
                            var driftTol = isHeartbeat ? 1.8 : 0.6;
                            if (!App.currentPlayback.is_live && Math.abs(mpv.position - targetSec) > driftTol) {
                                mpv.seekAbsolute(targetSec);
                            }
                            if (mpv.paused === playing) {
                                mpv.setPaused(!playing);
                            }
                            if (Math.abs(mpv.speed - spd) > 0.02) {
                                mpv.setSpeed(spd);
                            }
                        }
                        function onPartyFloatingChatBubble(senderName, message, msgId) {
                            if (App.sync && App.sync.partyChatMuted) return;
                            theater.pushFloatingChatBubble(senderName, message, msgId);
                        }
                    }

                    // Stream Error Recovery Card (Live TV dead feed / VOD mirror retry)
                    GlassPanel {
                        visible: mpv.engineReady && theater.streamError !== ""
                        anchors.centerIn: parent
                        width: Math.min(480, parent.width - 40)
                        height: errCol.implicitHeight + 36
                        panelRadius: 18
                        strong: true
                        accentRim: true
                        z: 20

                        Column {
                            id: errCol
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.top: parent.top
                            anchors.margins: 18
                            spacing: 12

                            Text {
                                width: parent.width
                                horizontalAlignment: Text.AlignHCenter
                                text: App.currentPlayback.is_live ? "Live Channel Stream Failed" : "Stream Playback Issue"
                                font.family: Theme.fontSans
                                font.pixelSize: 16
                                font.weight: Font.Bold
                                color: Theme.dangerRed
                            }

                            Text {
                                width: parent.width
                                horizontalAlignment: Text.AlignHCenter
                                text: theater.streamError
                                wrapMode: Text.WordWrap
                                font.family: Theme.fontMono
                                font.pixelSize: 12
                                color: Theme.muted
                            }

                            Row {
                                anchors.horizontalCenter: parent.horizontalCenter
                                spacing: 8

                                GoldButton {
                                    text: "Retry"
                                    compact: true
                                    onClicked: theater.startPlayback(App.currentPlayback)
                                }

                                GoldButton {
                                    visible: !!App.currentPlayback.is_live && (App.currentPlayback.live_streams || []).length > 1
                                    text: "Next Source"
                                    variant: "glass"
                                    compact: true
                                    onClicked: {
                                        var list = App.currentPlayback.live_streams || [];
                                        var nextIdx = ((App.currentPlayback.active_stream_index || 0) + 1) % list.length;
                                        var ch = App.currentPlayback.live_channel;
                                        Qt.callLater(function() { App.playLiveChannel(ch, nextIdx); });
                                    }
                                }

                                GoldButton {
                                    visible: !App.currentPlayback.is_live && !App.currentPlayback.is_offline
                                    text: "Switch Mirror"
                                    variant: "glass"
                                    compact: true
                                    onClicked: App.switchMirrorAndReload(mpv.position)
                                }

                                GoldButton {
                                    visible: App.vlc.available
                                    text: "Open VLC"
                                    variant: "glass"
                                    compact: true
                                    onClicked: App.openCurrentInVlc()
                                }
                            }
                        }
                    }

                    // Error fallback notice if libmpv-2.dll failed loading
                    Column {
                        visible: !mpv.engineReady
                        anchors.centerIn: parent
                        spacing: 12
                        width: Math.min(460, parent.width - 40)

                        Text {
                            width: parent.width
                            horizontalAlignment: Text.AlignHCenter
                            text: mpv.engineError || "libmpv-2.dll unavailable"
                            wrapMode: Text.WordWrap
                            color: "#F87171"
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                        }
                        GoldButton {
                            anchors.horizontalCenter: parent.horizontalCenter
                            text: "Open Stream in VLC Instead"
                            onClicked: App.openCurrentInVlc()
                        }
                    }

                    // Animated Double-Tap / Keyboard Seek Pulse Indicator (-10s / +10s)
                    Rectangle {
                        visible: theater.seekPulseAlpha > 0.02
                        opacity: theater.seekPulseAlpha
                        anchors.verticalCenter: parent.verticalCenter
                        x: theater.seekPulseRight ? parent.width * 0.72 - width * 0.5 : parent.width * 0.28 - width * 0.5
                        width: 88
                        height: 88
                        radius: 44
                        color: Qt.rgba(0.05, 0.06, 0.09, 0.78)
                        border.width: 1.5
                        border.color: Theme.borderGold

                        Text {
                            anchors.centerIn: parent
                            text: theater.seekPulseText
                            font.family: Theme.fontMono
                            font.pixelSize: 18
                            font.weight: Font.Black
                            color: Theme.ctaStart
                        }
                    }

                    // Buffering Liquid Glass Badge
                    Rectangle {
                        visible: mpv.buffering
                        anchors.centerIn: parent
                        width: 160
                        height: 40
                        radius: 20
                        color: Qt.rgba(0.05, 0.06, 0.09, 0.80)
                        border.width: 1
                        border.color: Theme.borderGold

                        Text {
                            anchors.centerIn: parent
                            text: "Buffering stream..."
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            font.weight: Font.Bold
                            color: Theme.ctaStart
                        }
                    }

                    // Android-style Gesture Zone: click play/pause, double-click left/right -10s/+10s, vertical drag Up/Down Left=Brightness / Right=Volume
                    MouseArea {
                        id: gestureArea
                        anchors.fill: parent
                        hoverEnabled: true
                        acceptedButtons: Qt.LeftButton
                        property real lastClickX: 0
                        property real pressX: 0
                        property real pressY: 0
                        property real lastDragY: 0
                        property string dragMode: ""
                        property bool dragConsumed: false
                        property bool waitingDoubleClick: false

                        Timer {
                            id: singleClickTimer
                            interval: 175
                            onTriggered: {
                                if (gestureArea.waitingDoubleClick) {
                                    gestureArea.waitingDoubleClick = false;
                                    if (!theater.controlsLocked) {
                                        if (!theater.partyCanControl) {
                                            App.showToast("Only the Watch Party host can control playback");
                                        } else {
                                            mpv.togglePlayPause();
                                        }
                                    }
                                    theater.controlsVisible = true;
                                    hudHideTimer.restart();
                                }
                            }
                        }

                        onPressed: function(m) {
                            pressX = m.x;
                            pressY = m.y;
                            lastDragY = m.y;
                            dragMode = "";
                            dragConsumed = false;
                        }
                        onPositionChanged: function(m) {
                            theater.controlsVisible = true;
                            hudHideTimer.restart();
                            if (pressed && !theater.controlsLocked) {
                                if (dragMode === "" && Math.abs(m.y - pressY) >= 10) {
                                    dragMode = (pressX < width * 0.5) ? "brightness" : "volume";
                                    dragConsumed = true;
                                    waitingDoubleClick = false;
                                    singleClickTimer.stop();
                                }
                                if (dragMode !== "") {
                                    var dy = lastDragY - m.y;
                                    lastDragY = m.y;
                                    var step = (dy / Math.max(180, height * 0.62)) * 110.0;
                                    if (dragMode === "brightness") theater.adjustBrightness(step);
                                    else theater.adjustVolume(step);
                                }
                            }
                        }
                        onClicked: function(m) {
                            theater.forceActiveFocus();
                            theater.audioMenuOpen = false;
                            theater.subMenuOpen = false;
                            theater.overflowMenuOpen = false;
                            if (dragConsumed) {
                                dragConsumed = false;
                                dragMode = "";
                                return;
                            }
                            if (theater.controlsLocked) {
                                theater.controlsVisible = !theater.controlsVisible;
                                return;
                            }
                            lastClickX = m.x;
                            waitingDoubleClick = true;
                            singleClickTimer.restart();
                        }
                        onDoubleClicked: function(m) {
                            waitingDoubleClick = false;
                            singleClickTimer.stop();
                            if (theater.controlsLocked) return;
                            if (!App.currentPlayback.is_live && m.x < width * 0.34) {
                                theater.performSeekStep(-10);
                            } else if (!App.currentPlayback.is_live && m.x > width * 0.66) {
                                theater.performSeekStep(10);
                            } else {
                                theater.toggleFullscreen();
                            }
                        }
                    }

                    // Desktop Mouse Wheel Up/Down over video: Left half = Brightness, Right half = Volume
                    WheelHandler {
                        enabled: theater.theaterActive && !theater.controlsLocked &&
                                 !theater.audioMenuOpen && !theater.subMenuOpen && !theater.overflowMenuOpen
                        acceptedDevices: PointerDevice.Mouse | PointerDevice.TouchPad
                        orientation: Qt.Vertical
                        onWheel: function(event) {
                            if (bottomHud.visible && point.position.y >= bottomHud.y - 6) {
                                event.accepted = false;
                                return;
                            }
                            var dy = event.pixelDelta && Math.abs(event.pixelDelta.y) > 0 ? event.pixelDelta.y : event.angleDelta.y;
                            if (dy === 0) {
                                event.accepted = false;
                                return;
                            }
                            var dir = dy > 0 ? 5 : -5;
                            if (point.position.x < viewportHost.width * 0.48) {
                                theater.adjustBrightness(dir);
                            } else {
                                theater.adjustVolume(dir);
                            }
                            event.accepted = true;
                        }
                    }

                    // Left Edge Meter: Video Brightness (10..150%)
                    Rectangle {
                        opacity: theater.edgeMeterType === "brightness" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 150 } }
                        anchors.left: parent.left
                        anchors.verticalCenter: parent.verticalCenter
                        anchors.leftMargin: 22
                        width: 56
                        height: 186
                        radius: 28
                        z: 18
                        color: Qt.rgba(0.05, 0.06, 0.10, 0.88)
                        border.width: 1
                        border.color: Theme.borderGold

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.topMargin: 14
                            anchors.bottomMargin: 12
                            spacing: 8

                            AuroraIcon {
                                Layout.alignment: Qt.AlignHCenter
                                name: "sun"
                                iconSize: 15
                                color: Theme.ctaStart
                            }

                            Item {
                                Layout.fillHeight: true
                                Layout.alignment: Qt.AlignHCenter
                                implicitWidth: 8
                                Layout.preferredWidth: 8
                                Rectangle {
                                    anchors.fill: parent
                                    radius: 4
                                    color: Qt.rgba(1, 1, 1, 0.18)
                                    Rectangle {
                                        anchors.left: parent.left
                                        anchors.right: parent.right
                                        anchors.bottom: parent.bottom
                                        radius: 4
                                        height: parent.height * Math.max(0.0, Math.min(1.0, (mpv.brightness - 10.0) / 140.0))
                                        gradient: Gradient {
                                            GradientStop { position: 0.0; color: Theme.ctaStart }
                                            GradientStop { position: 1.0; color: Theme.ctaEnd }
                                        }
                                    }
                                }
                            }

                            Text {
                                Layout.alignment: Qt.AlignHCenter
                                text: Math.round(mpv.brightness) + "%"
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: "#F8FAFC"
                            }
                        }
                    }

                    // Right Edge Meter: Volume (0..150%)
                    Rectangle {
                        opacity: theater.edgeMeterType === "volume" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 150 } }
                        anchors.right: parent.right
                        anchors.verticalCenter: parent.verticalCenter
                        anchors.rightMargin: 22
                        width: 56
                        height: 186
                        radius: 28
                        z: 18
                        color: Qt.rgba(0.05, 0.06, 0.10, 0.88)
                        border.width: 1
                        border.color: Theme.borderGold

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.topMargin: 14
                            anchors.bottomMargin: 12
                            spacing: 8

                            AuroraIcon {
                                Layout.alignment: Qt.AlignHCenter
                                name: mpv.volume <= 0 ? "volume_mute" : "volume"
                                iconSize: 15
                                color: Theme.ctaStart
                            }

                            Item {
                                Layout.fillHeight: true
                                Layout.alignment: Qt.AlignHCenter
                                implicitWidth: 8
                                Layout.preferredWidth: 8
                                Rectangle {
                                    anchors.fill: parent
                                    radius: 4
                                    color: Qt.rgba(1, 1, 1, 0.18)
                                    Rectangle {
                                        anchors.left: parent.left
                                        anchors.right: parent.right
                                        anchors.bottom: parent.bottom
                                        radius: 4
                                        height: parent.height * Math.max(0.0, Math.min(1.0, mpv.volume / 150.0))
                                        gradient: Gradient {
                                            GradientStop { position: 0.0; color: Theme.ctaStart }
                                            GradientStop { position: 1.0; color: Theme.ctaEnd }
                                        }
                                    }
                                }
                            }

                            Text {
                                Layout.alignment: Qt.AlignHCenter
                                text: Math.round(mpv.volume) + "%"
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: "#F8FAFC"
                            }
                        }
                    }

                    // Lock Controls Unlock Floating Pill
                    Rectangle {
                        visible: theater.controlsLocked && theater.controlsVisible
                        anchors.centerIn: parent
                        width: unlockRow.implicitWidth + 28
                        height: 40
                        radius: 20
                        color: Qt.rgba(0.06, 0.07, 0.11, 0.86)
                        border.width: 1
                        border.color: Theme.borderGold

                        Row {
                            id: unlockRow
                            anchors.centerIn: parent
                            spacing: 8
                            Text { text: "Controls Locked"; font.family: Theme.fontSans; font.pixelSize: 12; font.weight: Font.Bold; color: "#F8FAFC" }
                            Text { text: "Unlock"; font.family: Theme.fontMono; font.pixelSize: 12; font.weight: Font.Bold; color: Theme.ctaStart }
                        }

                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: theater.controlsLocked = false
                        }
                    }

                    // Dismissible Skip Intro +85s pill (hides on click, dismiss '×', or after 18s)
                    Rectangle {
                        id: skipIntroPill
                        opacity: theater.showSkipIntro ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.visible ? bottomHud.top : parent.bottom
                        anchors.rightMargin: 18
                        anchors.bottomMargin: bottomHud.visible ? 12 : 18
                        height: 36
                        width: skipPillRow.implicitWidth + 10
                        radius: 18
                        color: Qt.rgba(0.06, 0.07, 0.10, 0.88)
                        border.width: 1
                        border.color: Theme.borderGold

                        Row {
                            id: skipPillRow
                            anchors.centerIn: parent
                            spacing: 2

                            Item {
                                height: 34
                                width: skipRowInner.implicitWidth + 22

                                Row {
                                    id: skipRowInner
                                    anchors.centerIn: parent
                                    spacing: 5
                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: "Skip Intro +85s"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: Font.Bold
                                        color: skipBtnMouse.containsMouse ? "#FFE58F" : Theme.ctaStart
                                    }
                                    AuroraIcon {
                                        anchors.verticalCenter: parent.verticalCenter
                                        name: "arrow_right"
                                        iconSize: 12
                                        color: skipBtnMouse.containsMouse ? "#FFE58F" : Theme.ctaStart
                                    }
                                }

                                MouseArea {
                                    id: skipBtnMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        if (!theater.partyCanControl) {
                                            App.showToast("Only the Watch Party host can control playback");
                                            return;
                                        }
                                        theater.skipIntroDismissed = true;
                                        var nextSec = Math.max(0, mpv.duration > 0 ? Math.min(mpv.duration, mpv.position + 85) : (mpv.position + 85));
                                        mpv.seekRelative(85);
                                        if (App.sync && App.sync.partyActive && App.sync.canControlPartyPlayback && !theater._applyingRemoteSync && !theater._stoppingPlayback) {
                                            App.sync.sendPartyControl("seek", Math.round(nextSec * 1000), !mpv.paused, mpv.speed);
                                        }
                                        theater.triggerSeekPulse(85, true);
                                    }
                                }
                            }

                            Rectangle {
                                anchors.verticalCenter: parent.verticalCenter
                                width: 1
                                height: 16
                                color: Qt.rgba(1, 1, 1, 0.18)
                            }

                            Item {
                                width: 28
                                height: 34

                                AuroraIcon {
                                    anchors.centerIn: parent
                                    name: "close"
                                    iconSize: 11
                                    color: dismissMouse.containsMouse ? "#FFFFFF" : "#94A3B8"
                                }

                                MouseArea {
                                    id: dismissMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: theater.skipIntroDismissed = true
                                }
                            }
                        }
                    }

                    // Android Up Next Episode Overlay Card
                    Rectangle {
                        visible: theater.showUpNextOverlay
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.visible ? bottomHud.top : parent.bottom
                        anchors.rightMargin: 18
                        anchors.bottomMargin: 12
                        width: 290
                        height: 86
                        radius: 16
                        color: Qt.rgba(0.05, 0.06, 0.09, 0.90)
                        border.width: 1
                        border.color: Theme.borderGold

                        RowLayout {
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 10
                            Column {
                                Layout.fillWidth: true
                                spacing: 3
                                Text {
                                    text: "UP NEXT IN " + theater.remainingSec + "s"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.ctaStart
                                }
                                Text {
                                    width: parent.width
                                    text: theater.hasNextEpisode
                                          ? ("S" + App.currentPlayback.next_episode.season + "E" + App.currentPlayback.next_episode.episode + " \u2022 " + (App.currentPlayback.next_episode.name || "Next Episode"))
                                          : ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: "#FFFFFF"
                                    elide: Text.ElideRight
                                }
                            }
                            GoldButton {
                                text: "Play Now"
                                compact: true
                                onClicked: theater.playNextEpisodeNow()
                            }
                        }
                    }

                    // Floating Watch Party Chat Bubbles (top-left of video, max 3, 5s auto-fade)
                    Column {
                        id: floatingChatOverlay
                        visible: !!(App.sync && App.sync.partyActive && !App.sync.partyChatMuted && !theater.isPartyChatVisible && floatingBubblesModel.count > 0)
                        anchors.left: parent.left
                        anchors.top: parent.top
                        anchors.leftMargin: 16
                        anchors.topMargin: (theater.controlsVisible && !theater.controlsLocked) ? 70 : 16
                        Behavior on anchors.topMargin { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                        width: Math.min(340, Math.max(200, parent.width * 0.36))
                        spacing: 6
                        z: 19

                        Repeater {
                            model: floatingBubblesModel
                            delegate: Rectangle {
                                id: bubbleItem
                                readonly property real maxTextW: Math.max(120, floatingChatOverlay.width - 24)
                                width: Math.min(floatingChatOverlay.width, Math.max(140, Math.max(senderMetrics.advanceWidth, msgMetrics.advanceWidth) + 24))
                                height: bubbleCol.implicitHeight + 14
                                radius: 12
                                color: Qt.rgba(0.05, 0.06, 0.10, 0.84)
                                border.width: 1
                                border.color: Theme.borderGold
                                opacity: model.fading ? 0.0 : 1.0
                                Behavior on opacity { NumberAnimation { duration: 320; easing.type: Easing.OutCubic } }

                                TextMetrics {
                                    id: senderMetrics
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    text: model.sender || ""
                                }

                                TextMetrics {
                                    id: msgMetrics
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    text: model.message || ""
                                }

                                Column {
                                    id: bubbleCol
                                    anchors.left: parent.left
                                    anchors.right: parent.right
                                    anchors.top: parent.top
                                    anchors.leftMargin: 11
                                    anchors.rightMargin: 11
                                    anchors.topMargin: 7
                                    spacing: 2

                                    Text {
                                        width: parent.width
                                        text: model.sender || ""
                                        textFormat: Text.PlainText
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        font.weight: Font.Bold
                                        color: Theme.ctaStart
                                        elide: Text.ElideRight
                                    }

                                    Text {
                                        width: parent.width
                                        text: model.message || ""
                                        textFormat: Text.PlainText
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        color: "#F8FAFC"
                                        wrapMode: Text.WordWrap
                                        maximumLineCount: 3
                                        elide: Text.ElideRight
                                    }
                                }
                            }
                        }
                    }

                    // Minimal Top HUD Overlay (Title + Video Spec + Lock only)
                    Item {
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.top: parent.top
                        height: 64
                        opacity: (theater.controlsVisible && !theater.controlsLocked) ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180 } }

                        Rectangle {
                            anchors.fill: parent
                            gradient: Gradient {
                                GradientStop { position: 0.0; color: Qt.rgba(0.02, 0.03, 0.05, 0.78) }
                                GradientStop { position: 1.0; color: "transparent" }
                            }
                        }

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 20
                            anchors.rightMargin: 18
                            anchors.bottomMargin: 12
                            spacing: 10

                            Text {
                                text: App.currentPlayback.title || "Theater"
                                font.family: Theme.fontSans
                                font.pixelSize: 15
                                font.weight: Font.Bold
                                color: "#F8FAFC"
                                elide: Text.ElideRight
                                Layout.maximumWidth: Math.max(150, parent.width * 0.42)
                            }

                            Rectangle {
                                visible: theater.activeEpisodeCode !== ""
                                Layout.preferredHeight: 22
                                Layout.preferredWidth: epBadgeTxt.implicitWidth + 14
                                radius: 7
                                color: Qt.rgba(0.83, 0.69, 0.22, 0.26)
                                border.width: 1
                                border.color: Theme.borderGold
                                Text {
                                    id: epBadgeTxt
                                    anchors.centerIn: parent
                                    text: theater.activeEpisodeCode
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: Theme.ctaStart
                                }
                            }

                            Text {
                                visible: theater.activeEpisodeName !== ""
                                text: theater.activeEpisodeName
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Medium
                                color: "#E2E8F0"
                                elide: Text.ElideRight
                                Layout.maximumWidth: Math.max(120, parent.width * 0.30)
                            }

                            Text {
                                visible: mpv.videoInfo !== ""
                                text: mpv.videoInfo
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: "#CBD5E1"
                                opacity: 0.85
                                elide: Text.ElideRight
                                Layout.fillWidth: true
                            }

                            Item { visible: mpv.videoInfo === ""; Layout.fillWidth: true }

                            // Lock HUD button
                            Rectangle {
                                Layout.preferredHeight: 28
                                Layout.preferredWidth: lockRow.implicitWidth + 18
                                radius: 9
                                color: lockHover.containsMouse ? Qt.rgba(1, 1, 1, 0.22) : Qt.rgba(1, 1, 1, 0.12)
                                border.width: 1
                                border.color: Qt.rgba(1, 1, 1, 0.18)
                                Row {
                                    id: lockRow
                                    anchors.centerIn: parent
                                    spacing: 5
                                    AuroraIcon {
                                        anchors.verticalCenter: parent.verticalCenter
                                        name: "lock"
                                        iconSize: 12
                                        color: "#F8FAFC"
                                    }
                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: "Lock"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        font.weight: Font.SemiBold
                                        color: "#F8FAFC"
                                    }
                                }
                                MouseArea {
                                    id: lockHover
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: theater.controlsLocked = true
                                }
                            }
                        }
                    }

                    // Bottom Translucent Theater Control Deck
                    Rectangle {
                        id: bottomHud
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        anchors.margins: 14
                        height: 92
                        radius: 17
                        opacity: (theater.controlsVisible && !theater.controlsLocked) ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180 } }
                        color: Qt.rgba(0.06, 0.07, 0.11, 0.82)
                        border.width: 1
                        border.color: Qt.rgba(1, 1, 1, 0.20)

                        MouseArea { anchors.fill: parent }

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 8

                            Timer {
                                id: seekScrubTimer
                                property double pendingSec: -1
                                interval: 45
                                onTriggered: {
                                    if (pendingSec >= 0) {
                                        mpv.seekAbsolute(pendingSec);
                                    }
                                }
                            }

                            Slider {
                                id: seekSlider
                                visible: !App.currentPlayback.is_live && mpv.duration > 0
                                enabled: theater.partyCanControl
                                focusPolicy: Qt.NoFocus
                                Layout.fillWidth: true
                                height: 20
                                leftPadding: 0
                                rightPadding: 0
                                topPadding: 0
                                bottomPadding: 0
                                from: 0
                                to: Math.max(1.0, mpv.duration)
                                value: 0
                                onMoved: {
                                    if (!theater.partyCanControl) return;
                                    seekScrubTimer.pendingSec = value;
                                    if (!seekScrubTimer.running) seekScrubTimer.restart();
                                }
                                onPressedChanged: {
                                    if (!pressed && seekScrubTimer.pendingSec >= 0) {
                                        seekScrubTimer.stop();
                                        if (theater.partyCanControl) {
                                            mpv.seekAbsolute(seekScrubTimer.pendingSec);
                                            if (App.sync && App.sync.partyActive && App.sync.canControlPartyPlayback && !theater._applyingRemoteSync && !theater._stoppingPlayback) {
                                                App.sync.sendPartyControl("seek", Math.round(seekScrubTimer.pendingSec * 1000), !mpv.paused, mpv.speed);
                                            }
                                        }
                                        seekScrubTimer.pendingSec = -1;
                                    }
                                }

                                Binding {
                                    target: seekSlider
                                    property: "value"
                                    value: mpv.position
                                    when: !seekSlider.pressed && bottomHud.visible
                                    restoreMode: Binding.RestoreNone
                                }

                                background: Item {
                                    Rectangle {
                                        x: 7
                                        y: parent.height / 2 - height / 2
                                        width: Math.max(0, parent.width - 14)
                                        height: 5
                                        radius: 2.5
                                        color: Qt.rgba(1, 1, 1, 0.22)
                                        clip: true

                                        Rectangle {
                                            width: Math.max(0, Math.min(parent.width, seekSlider.visualPosition * parent.width))
                                            height: parent.height
                                            radius: 2.5
                                            gradient: Gradient {
                                                orientation: Gradient.Horizontal
                                                GradientStop { position: 0.0; color: Theme.ctaStart }
                                                GradientStop { position: 1.0; color: Theme.ctaEnd }
                                            }
                                        }
                                    }
                                }

                                handle: Rectangle {
                                    x: seekSlider.visualPosition * Math.max(0, seekSlider.availableWidth - width)
                                    y: seekSlider.availableHeight / 2 - height / 2
                                    width: 14
                                    height: 14
                                    radius: 7
                                    color: Theme.ctaStart
                                    border.width: 1.5
                                    border.color: "#141005"
                                }
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8

                                Rectangle {
                                    Layout.preferredWidth: 38
                                    Layout.preferredHeight: 38
                                    radius: 19
                                    gradient: Gradient {
                                        GradientStop { position: 0.0; color: Theme.ctaStart }
                                        GradientStop { position: 1.0; color: Theme.ctaEnd }
                                    }
                                    PlayPauseIcon {
                                        anchors.centerIn: parent
                                        paused: mpv.paused
                                        color: Theme.ctaInk
                                        iconSize: 16
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            if (!theater.partyCanControl) {
                                                App.showToast("Only the Watch Party host can control playback");
                                                return;
                                            }
                                            mpv.togglePlayPause();
                                            theater.controlsVisible = true;
                                            hudHideTimer.restart();
                                        }
                                    }
                                }

                                Repeater {
                                    model: App.currentPlayback.is_live ? [] : [{ d: -10, t: "-10s" }, { d: 10, t: "+10s" }]
                                    delegate: Rectangle {
                                        Layout.preferredWidth: 44
                                        Layout.preferredHeight: 30
                                        radius: 9
                                        color: Qt.rgba(1, 1, 1, 0.12)
                                        border.width: 1
                                        border.color: Qt.rgba(1, 1, 1, 0.18)
                                        Text {
                                            anchors.centerIn: parent
                                            text: modelData.t
                                            font.family: Theme.fontMono
                                            font.pixelSize: 11
                                            color: "#F8FAFC"
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: theater.performSeekStep(modelData.d)
                                        }
                                    }
                                }

                                Text {
                                    text: App.currentPlayback.is_live
                                          ? "\u25CF LIVE"
                                          : (bottomHud.visible ? (App.formatDuration(seekSlider.pressed ? seekSlider.value : mpv.position) + " / " + App.formatDuration(mpv.duration)) : "")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 12
                                    color: App.currentPlayback.is_live ? "#86EFAC" : "#F8FAFC"
                                }

                                Item { Layout.fillWidth: true }

                                // Audio Tracks Popover Trigger
                                Rectangle {
                                    visible: mpv.audioTracks.length > 0
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: audRow.implicitWidth + 18
                                    radius: 9
                                    color: theater.audioMenuOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.30) : Qt.rgba(1, 1, 1, 0.11)
                                    Row {
                                        id: audRow
                                        anchors.centerIn: parent
                                        spacing: 5
                                        AuroraIcon {
                                            anchors.verticalCenter: parent.verticalCenter
                                            name: "audio_bars"
                                            iconSize: 13
                                            color: theater.audioMenuOpen ? Theme.ctaStart : "#F8FAFC"
                                        }
                                        Text {
                                            anchors.verticalCenter: parent.verticalCenter
                                            text: "Audio"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            font.weight: Font.Medium
                                            color: theater.audioMenuOpen ? Theme.ctaStart : "#F8FAFC"
                                        }
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            theater.subMenuOpen = false;
                                            theater.overflowMenuOpen = false;
                                            theater.audioMenuOpen = !theater.audioMenuOpen;
                                        }
                                    }
                                }

                                // Subtitle Tracks Popover Trigger
                                Rectangle {
                                    visible: !App.currentPlayback.is_live
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: subRow.implicitWidth + 18
                                    radius: 9
                                    color: theater.subMenuOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.30) : Qt.rgba(1, 1, 1, 0.11)
                                    Row {
                                        id: subRow
                                        anchors.centerIn: parent
                                        spacing: 5
                                        AuroraIcon {
                                            anchors.verticalCenter: parent.verticalCenter
                                            name: "subtitles"
                                            iconSize: 13
                                            color: theater.subMenuOpen ? Theme.ctaStart : "#F8FAFC"
                                        }
                                        Text {
                                            anchors.verticalCenter: parent.verticalCenter
                                            text: "Subs"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            font.weight: Font.Medium
                                            color: theater.subMenuOpen ? Theme.ctaStart : "#F8FAFC"
                                        }
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            theater.audioMenuOpen = false;
                                            theater.overflowMenuOpen = false;
                                            theater.subMenuOpen = !theater.subMenuOpen;
                                        }
                                    }
                                }

                                // Watch Party Quick Button (toggles Party drawer tab when windowed; opens modal in fullscreen/PiP)
                                Rectangle {
                                    readonly property bool partyLive: !!(App.sync && App.sync.partyActive)
                                    readonly property int unread: (App.sync && App.sync.partyActive) ? (App.sync.partyUnreadCount || 0) : 0
                                    readonly property bool isDrawerParty: !theater.fullscreenActive && !theater.pipActive && theater.drawerOpen && theater.drawerTab === 2
                                    readonly property bool showLabel: bottomHud.width >= 760
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: showLabel ? (hudPartyRow.implicitWidth + 18) : 34
                                    radius: 9
                                    color: partyLive
                                           ? Qt.rgba(0.13, 0.77, 0.37, 0.24)
                                           : (isDrawerParty ? Qt.rgba(0.83, 0.69, 0.22, 0.30) : (hudPartyHover.containsMouse ? Qt.rgba(1, 1, 1, 0.18) : Qt.rgba(1, 1, 1, 0.11)))
                                    border.width: (partyLive || isDrawerParty) ? 1 : 0
                                    border.color: partyLive ? Theme.okGreen : Theme.borderGold

                                    Row {
                                        id: hudPartyRow
                                        anchors.centerIn: parent
                                        spacing: 5
                                        Rectangle {
                                            visible: parent.parent.partyLive
                                            width: 6
                                            height: 6
                                            radius: 3
                                            color: Theme.okGreen
                                            anchors.verticalCenter: parent.verticalCenter
                                        }
                                        AuroraIcon {
                                            visible: !parent.parent.partyLive
                                            anchors.verticalCenter: parent.verticalCenter
                                            name: "users"
                                            iconSize: 13
                                            color: parent.parent.isDrawerParty ? Theme.ctaStart : "#F8FAFC"
                                        }
                                        Text {
                                            visible: parent.parent.showLabel
                                            anchors.verticalCenter: parent.verticalCenter
                                            text: parent.parent.partyLive
                                                  ? ("Party \u2022 " + (App.sync.partyMembers || 1))
                                                  : "Party"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            font.weight: Font.Medium
                                            color: parent.parent.partyLive
                                                   ? "#86EFAC"
                                                   : (parent.parent.isDrawerParty ? Theme.ctaStart : "#F8FAFC")
                                        }
                                    }

                                    Rectangle {
                                        visible: parent.unread > 0
                                        width: 8
                                        height: 8
                                        radius: 4
                                        color: Theme.ctaStart
                                        anchors.top: parent.top
                                        anchors.right: parent.right
                                        anchors.topMargin: -2
                                        anchors.rightMargin: -2
                                    }

                                    MouseArea {
                                        id: hudPartyHover
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            theater.audioMenuOpen = false;
                                            theater.subMenuOpen = false;
                                            theater.overflowMenuOpen = false;
                                            theater.hudEpisodesOpen = false;
                                            if (!theater.fullscreenActive && !theater.pipActive) {
                                                if (theater.drawerOpen && theater.drawerTab === 2) {
                                                    theater.drawerOpen = false;
                                                } else {
                                                    theater.drawerTab = 2;
                                                    theater.drawerOpen = true;
                                                }
                                            } else {
                                                theater.openJoinPartyRequested();
                                            }
                                        }
                                    }
                                }

                                // Quick Next Episode Skip Button
                                Rectangle {
                                    visible: theater.hasNextEpisode
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: nextEpHudRow.implicitWidth + 16
                                    radius: 9
                                    color: nextEpHudHover.containsMouse ? Qt.rgba(0.83, 0.69, 0.22, 0.34) : Qt.rgba(1, 1, 1, 0.11)
                                    border.width: nextEpHudHover.containsMouse ? 1 : 0
                                    border.color: Theme.borderGold
                                    RowLayout {
                                        id: nextEpHudRow
                                        anchors.centerIn: parent
                                        spacing: 5
                                        AuroraIcon {
                                            name: "next"
                                            iconSize: 12
                                            color: "#F8FAFC"
                                        }
                                        Text {
                                            text: "Next"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 11
                                            font.weight: Font.Bold
                                            color: "#F8FAFC"
                                        }
                                    }
                                    MouseArea {
                                        id: nextEpHudHover
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.playNextEpisodeNow()
                                    }
                                }

                                // Player HUD Episodes List Trigger (works in both windowed AND fullscreen!)
                                Rectangle {
                                    visible: theater.hasEpisodes
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: epsHudRow.implicitWidth + 18
                                    radius: 9
                                    color: theater.hudEpisodesOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.32) : Qt.rgba(1, 1, 1, 0.11)
                                    border.width: theater.hudEpisodesOpen ? 1 : 0
                                    border.color: Theme.borderGold
                                    RowLayout {
                                        id: epsHudRow
                                        anchors.centerIn: parent
                                        spacing: 5
                                        AuroraIcon {
                                            name: "list"
                                            iconSize: 13
                                            color: theater.hudEpisodesOpen ? Theme.ctaStart : "#F8FAFC"
                                        }
                                        Text {
                                            text: "Episodes"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 11
                                            font.weight: Font.Bold
                                            color: theater.hudEpisodesOpen ? Theme.ctaStart : "#F8FAFC"
                                        }
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            theater.audioMenuOpen = false;
                                            theater.subMenuOpen = false;
                                            theater.overflowMenuOpen = false;
                                            theater.hudEpisodesOpen = !theater.hudEpisodesOpen;
                                            if (theater.hudEpisodesOpen) {
                                                hudHideTimer.stop();
                                                theater.hudSelectedSeason = 0;
                                                Qt.callLater(function() {
                                                    if (theater.activeEpisodeIndex >= 0 && theater.activeEpisodeIndex < hudEpisodesList.count) {
                                                        hudEpisodesList.positionViewAtIndex(theater.activeEpisodeIndex, ListView.Center);
                                                    }
                                                });
                                            }
                                        }
                                    }
                                }

                                // More (•••) Overflow Menu Trigger (absorbs Brightness, Aspect, Speed, Mirror, Download, Handoff, VLC, Shortcuts)
                                Rectangle {
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 34
                                    radius: 9
                                    color: theater.overflowMenuOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.32) : Qt.rgba(1, 1, 1, 0.11)
                                    border.width: theater.overflowMenuOpen ? 1 : 0
                                    border.color: Theme.borderGold
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: "more"
                                        iconSize: 15
                                        color: theater.overflowMenuOpen ? Theme.ctaStart : "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            theater.audioMenuOpen = false;
                                            theater.subMenuOpen = false;
                                            theater.hudEpisodesOpen = false;
                                            theater.overflowMenuOpen = !theater.overflowMenuOpen;
                                        }
                                    }
                                }

                                Rectangle {
                                    visible: !theater.fullscreenActive && !theater.pipActive
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 34
                                    radius: 9
                                    color: theater.drawerOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.28) : Qt.rgba(1, 1, 1, 0.11)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: theater.drawerOpen ? "panel_close" : "panel_open"
                                        iconSize: 14
                                        color: theater.drawerOpen ? Theme.ctaStart : "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.drawerOpen = !theater.drawerOpen
                                    }
                                }

                                // Mini Always-on-Top PiP Toggle (P)
                                Rectangle {
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 34
                                    radius: 9
                                    color: theater.pipActive ? Qt.rgba(0.83, 0.69, 0.22, 0.34) : Qt.rgba(1, 1, 1, 0.11)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: "pip"
                                        iconSize: 14
                                        color: theater.pipActive ? Theme.ctaStart : "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.togglePip()
                                    }
                                }

                                Rectangle {
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 34
                                    radius: 9
                                    color: Qt.rgba(1, 1, 1, 0.11)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: theater.fullscreenActive ? "fullscreen_exit" : "fullscreen"
                                        iconSize: 14
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.toggleFullscreen()
                                    }
                                }
                            }
                        }
                    }

                    // Unified More (•••) Overflow Popover
                    TheaterOverflowMenu {
                        isOpen: theater.overflowMenuOpen
                        brightness: mpv.brightness
                        aspectMode: mpv.aspectMode
                        speed: mpv.speed
                        isLive: !!App.currentPlayback.is_live
                        isOffline: !!App.currentPlayback.is_offline
                        canDownload: !App.currentPlayback.is_live && !App.currentPlayback.is_offline && (App.currentPlayback.download_url || "") !== ""
                        canControlPlayback: theater.partyCanControl
                        activeNodeText: App.proxy.activeNodes !== "" ? App.proxy.activeNodes : App.proxy.activeNode
                        throughputMbps: App.proxy.throughputMbps
                        onCloseRequested: theater.overflowMenuOpen = false
                        onBrightnessAdjusted: function(val) {
                            mpv.setBrightness(val);
                            theater.edgeMeterType = "brightness";
                            edgeMeterHideTimer.restart();
                        }
                        onAspectSelected: function(mode) {
                            mpv.setAspectMode(mode);
                            App.showToast("Aspect: " + mode.toUpperCase());
                        }
                        onSpeedSelected: function(spd) {
                            mpv.setSpeed(spd);
                        }
                        onSwitchMirrorRequested: App.switchMirrorAndReload(mpv.position)
                        onDownloadRequested: App.enqueueDownload(
                            App.currentPlayback.title_id || 0,
                            App.currentPlayback.msg_id || 0,
                            App.currentPlayback.title || "AuroraPlay",
                            App.currentPlayback.file_name || "video.mkv",
                            App.currentPlayback.quality_label || "",
                            App.currentPlayback.poster_url || "",
                            App.currentPlayback.download_url || ""
                        )
                        onHandoffRequested: App.sendVideoHandoff(Math.round(mpv.position * 1000))
                        onOpenVlcRequested: App.openCurrentInVlc()
                        onOpenShortcutsRequested: theater.openShortcutsRequested()
                    }

                    // Audio Popover
                    Rectangle {
                        visible: theater.audioMenuOpen
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.visible ? bottomHud.top : parent.bottom
                        anchors.rightMargin: 132
                        anchors.bottomMargin: 8
                        z: 24
                        width: 280
                        height: Math.min(260, audListCol.implicitHeight + 20)
                        radius: 14
                        color: Qt.rgba(0.06, 0.07, 0.10, 0.95)
                        border.width: 1
                        border.color: Theme.borderGold

                        MouseArea { anchors.fill: parent }

                        Flickable {
                            anchors.fill: parent
                            anchors.margins: 10
                            contentHeight: audListCol.implicitHeight
                            clip: true

                            Column {
                                id: audListCol
                                width: parent.width
                                spacing: 4
                                Repeater {
                                    model: mpv.audioTracks
                                    delegate: Rectangle {
                                        width: audListCol.width
                                        height: 34
                                        radius: 8
                                        color: modelData.selected ? Qt.rgba(0.83, 0.69, 0.22, 0.25) : "transparent"
                                        RowLayout {
                                            anchors.fill: parent
                                            anchors.leftMargin: 10
                                            anchors.rightMargin: 10
                                            spacing: 8
                                            AuroraIcon {
                                                visible: !!modelData.selected
                                                name: "check"
                                                iconSize: 12
                                                color: Theme.ctaStart
                                                Layout.preferredWidth: 12
                                                Layout.preferredHeight: 12
                                            }
                                            Item {
                                                visible: !modelData.selected
                                                Layout.preferredWidth: 12
                                                Layout.preferredHeight: 12
                                            }
                                            Text {
                                                Layout.fillWidth: true
                                                text: modelData.label || "Track"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                color: modelData.selected ? Theme.ctaStart : "#F8FAFC"
                                                elide: Text.ElideRight
                                            }
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                mpv.setAudioTrack(modelData.id);
                                                App.prefAudioLang = modelData.lang || "";
                                                theater.audioMenuOpen = false;
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Subtitle Popover
                    Rectangle {
                        visible: theater.subMenuOpen
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.visible ? bottomHud.top : parent.bottom
                        anchors.rightMargin: 72
                        anchors.bottomMargin: 8
                        z: 24
                        width: 280
                        height: Math.min(260, subListCol.implicitHeight + 20)
                        radius: 14
                        color: Qt.rgba(0.06, 0.07, 0.10, 0.95)
                        border.width: 1
                        border.color: Theme.borderGold

                        MouseArea { anchors.fill: parent }

                        Flickable {
                            anchors.fill: parent
                            anchors.margins: 10
                            contentHeight: subListCol.implicitHeight
                            clip: true

                            Column {
                                id: subListCol
                                width: parent.width
                                spacing: 4

                                Rectangle {
                                    width: subListCol.width
                                    height: 34
                                    radius: 8
                                    color: mpv.currentSubtitleId <= 0 ? Qt.rgba(0.83, 0.69, 0.22, 0.25) : "transparent"
                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.leftMargin: 10
                                        anchors.rightMargin: 10
                                        spacing: 8
                                        AuroraIcon {
                                            visible: mpv.currentSubtitleId <= 0
                                            name: "check"
                                            iconSize: 12
                                            color: Theme.ctaStart
                                            Layout.preferredWidth: 12
                                            Layout.preferredHeight: 12
                                        }
                                        Item {
                                            visible: mpv.currentSubtitleId > 0
                                            Layout.preferredWidth: 12
                                            Layout.preferredHeight: 12
                                        }
                                        Text {
                                            Layout.fillWidth: true
                                            text: "Off (Disabled)"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            color: mpv.currentSubtitleId <= 0 ? Theme.ctaStart : "#F8FAFC"
                                        }
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            mpv.setSubtitleTrack(0);
                                            App.prefSubtitleLang = "off";
                                            theater.subMenuOpen = false;
                                        }
                                    }
                                }

                                Repeater {
                                    model: mpv.subtitleTracks
                                    delegate: Rectangle {
                                        width: subListCol.width
                                        height: 34
                                        radius: 8
                                        color: modelData.selected ? Qt.rgba(0.83, 0.69, 0.22, 0.25) : "transparent"
                                        RowLayout {
                                            anchors.fill: parent
                                            anchors.leftMargin: 10
                                            anchors.rightMargin: 10
                                            spacing: 8
                                            AuroraIcon {
                                                visible: !!modelData.selected
                                                name: "check"
                                                iconSize: 12
                                                color: Theme.ctaStart
                                                Layout.preferredWidth: 12
                                                Layout.preferredHeight: 12
                                            }
                                            Item {
                                                visible: !modelData.selected
                                                Layout.preferredWidth: 12
                                                Layout.preferredHeight: 12
                                            }
                                            Text {
                                                Layout.fillWidth: true
                                                text: modelData.label || "Subtitles"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                color: modelData.selected ? Theme.ctaStart : "#F8FAFC"
                                                elide: Text.ElideRight
                                            }
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                mpv.setSubtitleTrack(modelData.id);
                                                App.prefSubtitleLang = modelData.lang || "";
                                                theater.subMenuOpen = false;
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Frosted HUD Episodes Popover (works in both windowed AND fullscreen!)
                    GlassPanel {
                        id: hudEpisodesPopup
                        visible: theater.hudEpisodesOpen && theater.hasEpisodes && !theater.controlsLocked
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        anchors.rightMargin: 16
                        anchors.bottomMargin: 82
                        width: Math.min(360, parent.width - 32)
                        height: Math.min(400, parent.height - 130)
                        panelRadius: 16
                        strong: true
                        accentRim: true
                        elevation: "floating"
                        z: 30

                        MouseArea {
                            anchors.fill: parent
                            hoverEnabled: true
                            onEntered: hudHideTimer.stop()
                        }

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 8

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8
                                Text {
                                    text: "Episodes"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 14
                                    font.weight: Font.Black
                                    color: Theme.text
                                    Layout.fillWidth: true
                                }
                                Text {
                                    text: (App.currentPlayback && App.currentPlayback.episodes ? App.currentPlayback.episodes.length : 0) + " eps"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    color: Theme.muted
                                }
                                GoldButton {
                                    iconName: "close"
                                    iconOnly: true
                                    variant: "ghost"
                                    compact: true
                                    onClicked: theater.hudEpisodesOpen = false
                                }
                            }

                            // Season Filter Pills (only when >1 season)
                            Flow {
                                visible: theater.episodeSeasons.length > 1
                                Layout.fillWidth: true
                                spacing: 6
                                GoldButton {
                                    text: "All"
                                    variant: theater.hudSelectedSeason === 0 ? "gold" : "ghost"
                                    compact: true
                                    onClicked: theater.hudSelectedSeason = 0
                                }
                                Repeater {
                                    model: theater.episodeSeasons
                                    delegate: GoldButton {
                                        text: "S" + modelData
                                        variant: theater.hudSelectedSeason === modelData ? "gold" : "ghost"
                                        compact: true
                                        onClicked: theater.hudSelectedSeason = modelData
                                    }
                                }
                            }

                            ListView {
                                id: hudEpisodesList
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                clip: true
                                spacing: 5
                                boundsBehavior: Flickable.StopAtBounds
                                model: theater.hudVisibleEpisodes

                                ScrollBar.vertical: ScrollBar {
                                    policy: ScrollBar.AsNeeded
                                    width: 5
                                }

                                delegate: Rectangle {
                                    readonly property var bf: modelData.best_file || ({})
                                    readonly property int epMsgId: Number(bf.msg_id || 0)
                                    readonly property bool isCurrent: epMsgId > 0 && epMsgId === Number((App.currentPlayback && App.currentPlayback.msg_id) || 0)
                                    readonly property string epCode: "S" + (modelData.season < 10 ? "0" : "") + (modelData.season || 1) +
                                                                     "E" + (modelData.episode < 10 ? "0" : "") + (modelData.episode || (index + 1))

                                    width: ListView.view ? (ListView.view.width - 8) : 300
                                    height: 52
                                    radius: 10
                                    color: isCurrent
                                           ? Theme.surfaceTonalActive
                                           : (hudEpHover.containsMouse ? Theme.surfaceTonalHover : Theme.surfaceTonal)
                                    border.width: isCurrent ? 1 : 0
                                    border.color: Theme.borderGold

                                    MouseArea {
                                        id: hudEpHover
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            if (App.sync && App.sync.partyActive && !App.sync.partyIsHost) {
                                                App.showToast("Only the Watch Party host can switch episodes");
                                                return;
                                            }
                                            theater.hudEpisodesOpen = false;
                                            App.playEpisodeItem(modelData);
                                        }
                                    }

                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.leftMargin: 10
                                        anchors.rightMargin: 10
                                        spacing: 8
                                        ColumnLayout {
                                            Layout.fillWidth: true
                                            spacing: 2
                                            RowLayout {
                                                spacing: 6
                                                Text {
                                                    text: epCode
                                                    font.family: Theme.fontMono
                                                    font.pixelSize: 10
                                                    font.weight: Font.Bold
                                                    color: isCurrent ? Theme.goldBright : Theme.muted
                                                }
                                                Text {
                                                    visible: isCurrent
                                                    text: "PLAYING"
                                                    font.family: Theme.fontMono
                                                    font.pixelSize: 9
                                                    font.weight: Font.Bold
                                                    color: Theme.okGreen
                                                }
                                            }
                                            Text {
                                                Layout.fillWidth: true
                                                text: modelData.name || modelData.title || ("Episode " + (modelData.episode || (index + 1)))
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                font.weight: isCurrent ? Font.Bold : Font.DemiBold
                                                color: Theme.text
                                                elide: Text.ElideRight
                                            }
                                        }
                                        Text {
                                            visible: !!(bf && bf.quality_label)
                                            text: String(bf.quality_label || "")
                                            font.family: Theme.fontMono
                                            font.pixelSize: 9
                                            color: Theme.muted
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }

        // Right Frosted Slide-Over Inspector Drawer (closed by default for Pure Cinema Mode)
        GlassPanel {
            visible: !theater.fullscreenActive && !theater.pipActive && theater.drawerOpen
            Layout.preferredWidth: theater.width < 1100 ? 276 : 316
            Layout.fillHeight: true
            panelRadius: 18
            strong: true

            ColumnLayout {
                anchors.fill: parent
                anchors.margins: 14
                spacing: 12

                // Guaranteed single-row underline tab bar + close icon (never wraps at 1000/1280/1360px)
                Item {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 36

                    RowLayout {
                        anchors.fill: parent
                        spacing: 12

                        GoldButton {
                            text: "Tracks"
                            variant: "tab"
                            selected: theater.drawerTab === 0
                            onClicked: theater.drawerTab = 0
                        }

                        GoldButton {
                            visible: theater.hasEpisodes
                            text: "Eps"
                            variant: "tab"
                            selected: theater.drawerTab === 1
                            onClicked: theater.drawerTab = 1
                        }

                        GoldButton {
                            text: "Party"
                            badge: (App.sync && App.sync.partyActive && App.sync.partyUnreadCount > 0) ? String(App.sync.partyUnreadCount) : ""
                            variant: "tab"
                            selected: theater.drawerTab === 2
                            onClicked: theater.drawerTab = 2
                        }

                        GoldButton {
                            text: App.downloads.activeCount > 0 ? ("Saved " + App.downloads.activeCount) : "Saved"
                            variant: "tab"
                            selected: theater.drawerTab === 3
                            onClicked: theater.drawerTab = 3
                        }

                        Item { Layout.fillWidth: true }

                        GoldButton {
                            iconName: "close"
                            iconOnly: true
                            variant: "ghost"
                            compact: true
                            onClicked: theater.drawerOpen = false
                        }
                    }

                    Rectangle {
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        height: 1
                        color: Theme.dividerSubtle
                    }
                }

                Flickable {
                    id: tracksFlick
                    visible: theater.drawerTab === 0
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    contentHeight: trCol.implicitHeight
                    boundsBehavior: Flickable.StopAtBounds
                    clip: true

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    SmoothScrollBehavior {
                        target: tracksFlick
                        wheelStepPx: 140
                    }

                    Column {
                        id: trCol
                        width: parent.width
                        spacing: 12

                        // Stream Diagnostics Pill
                        GlassPanel {
                            visible: !App.currentPlayback.is_live && (mpv.videoInfo !== "" || App.proxy.activeNodes !== "" || App.proxy.activeNode !== "")
                            width: trCol.width
                            height: diagCol.implicitHeight + 18
                            panelRadius: 12
                            elevation: "tonal"

                            Column {
                                id: diagCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 9
                                spacing: 3
                                RowLayout {
                                    width: parent.width
                                    spacing: 6
                                    Text {
                                        Layout.fillWidth: true
                                        text: mpv.videoInfo || "Direct Hardware Pipeline"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        font.weight: Font.Bold
                                        color: Theme.text
                                        elide: Text.ElideRight
                                    }
                                    Rectangle {
                                        readonly property bool isOffline: !!App.currentPlayback.is_offline
                                        readonly property bool isPersonal: !isOffline && App.proxy.activeRouteKind === "personal"
                                        height: 18
                                        width: routeLbl.implicitWidth + 10
                                        radius: 9
                                        color: isPersonal ? Theme.okBg : Theme.surfaceTonal
                                        Text {
                                            id: routeLbl
                                            anchors.centerIn: parent
                                            text: parent.isOffline ? "OFFLINE" : (parent.isPersonal ? "PERSONAL" : "CLUSTER")
                                            font.family: Theme.fontMono
                                            font.pixelSize: 9
                                            font.weight: Font.Bold
                                            color: parent.isOffline ? Theme.textSub : (parent.isPersonal ? Theme.okGreen : Theme.goldBright)
                                        }
                                    }
                                }
                                Text {
                                    width: parent.width
                                    readonly property string nodesTxt: App.proxy.activeNodes !== "" ? App.proxy.activeNodes : (App.proxy.activeNode !== "" ? App.proxy.activeNode : "CDN Direct")
                                    readonly property string modeTxt: App.proxy.clusterMode ? (" [" + String(App.proxy.clusterMode).toUpperCase() + "]") : ""
                                    text: nodesTxt + modeTxt +
                                          (App.proxy.throughputMbps > 0.05 ? (" \u2022 " + App.proxy.throughputMbps.toFixed(1) + " Mbps") : "")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    color: Theme.okGreen
                                    wrapMode: Text.WordWrap
                                }
                            }
                        }

                        // Live TV Now Showing / Up Next EPG Card (F2)
                        GlassPanel {
                            visible: !!App.currentPlayback.is_live && !!(App.liveEpgData && App.liveEpgData.now_showing && App.liveEpgData.now_showing.title)
                            width: trCol.width
                            height: epgCol.implicitHeight + 18
                            panelRadius: 12
                            elevation: "tonal"
                            highlighted: true

                            Column {
                                id: epgCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 9
                                spacing: 4
                                Text {
                                    text: "ON NOW"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                                Text {
                                    width: parent.width
                                    text: (App.liveEpgData && App.liveEpgData.now_showing && App.liveEpgData.now_showing.title) || ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                                Text {
                                    visible: !!(App.liveEpgData && App.liveEpgData.up_next && App.liveEpgData.up_next.title)
                                    width: parent.width
                                    text: "Next: " + ((App.liveEpgData && App.liveEpgData.up_next && App.liveEpgData.up_next.title) || "")
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    color: Theme.muted
                                    elide: Text.ElideRight
                                }
                            }
                        }

                        Column {
                            visible: !!App.currentPlayback.is_live && (App.currentPlayback.live_streams || []).length > 0
                            width: parent.width
                            spacing: 6

                            Text {
                                text: "STREAM SOURCES"
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                font.weight: Font.Bold
                                color: Theme.muted
                            }

                            Repeater {
                                model: App.currentPlayback.live_streams || []
                                delegate: GlassPanel {
                                    width: trCol.width
                                    height: 44
                                    panelRadius: 11
                                    highlighted: (App.currentPlayback.active_stream_index || 0) === index
                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.margins: 10
                                        Text {
                                            Layout.fillWidth: true
                                            text: (modelData.title || modelData.quality || ("Stream " + (index + 1))) +
                                                  (modelData.health_status === "dead" ? " (Offline)"
                                                   : (modelData.latency_ms > 0 ? (" \u2022 " + modelData.latency_ms + "ms") : ""))
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            font.weight: ((App.currentPlayback.active_stream_index || 0) === index) ? Font.Bold : Font.Normal
                                            color: modelData.health_status === "dead" ? Theme.dangerRed : Theme.text
                                            elide: Text.ElideRight
                                        }
                                        GoldButton {
                                            text: ((App.currentPlayback.active_stream_index || 0) === index) ? "Active" : "Tune"
                                            variant: ((App.currentPlayback.active_stream_index || 0) === index) ? "gold" : "glass"
                                            compact: true
                                            onClicked: {
                                                var ch = App.currentPlayback.live_channel;
                                                var idx = index;
                                                Qt.callLater(function() { App.playLiveChannel(ch, idx); });
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        Text {
                            visible: mpv.audioTracks.length > 0
                            text: "AUDIO STREAMS"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.muted
                        }

                        Repeater {
                            model: mpv.audioTracks
                            delegate: GlassPanel {
                                width: trCol.width
                                height: 40
                                panelRadius: 10
                                elevation: "tonal"
                                highlighted: !!modelData.selected
                                RowLayout {
                                    anchors.fill: parent
                                    anchors.margins: 10
                                    Text {
                                        Layout.fillWidth: true
                                        text: modelData.label || "Audio"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: modelData.selected ? Font.Bold : Font.Normal
                                        color: Theme.text
                                        elide: Text.ElideRight
                                    }
                                    Text {
                                        visible: !!modelData.selected
                                        text: "Active"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.goldBright
                                    }
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        mpv.setAudioTrack(modelData.id);
                                        App.prefAudioLang = modelData.lang || "";
                                    }
                                }
                            }
                        }

                        Text {
                            visible: mpv.subtitleTracks.length > 0
                            text: "SUBTITLE STREAMS"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.muted
                        }

                        // Explicit Off row matching Subtitle popover
                        GlassPanel {
                            visible: mpv.subtitleTracks.length > 0
                            width: trCol.width
                            height: 38
                            panelRadius: 10
                            elevation: "tonal"
                            highlighted: mpv.currentSubtitleId <= 0
                            RowLayout {
                                anchors.fill: parent
                                anchors.margins: 10
                                Text {
                                    Layout.fillWidth: true
                                    text: "Off (Disabled)"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.text
                                }
                                Text {
                                    visible: mpv.currentSubtitleId <= 0
                                    text: "On"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    color: Theme.goldBright
                                }
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: {
                                    mpv.setSubtitleTrack(0);
                                    App.prefSubtitleLang = "off";
                                }
                            }
                        }

                        Repeater {
                            model: mpv.subtitleTracks
                            delegate: GlassPanel {
                                width: trCol.width
                                height: 40
                                panelRadius: 10
                                elevation: "tonal"
                                highlighted: !!modelData.selected
                                RowLayout {
                                    anchors.fill: parent
                                    anchors.margins: 10
                                    Text {
                                        Layout.fillWidth: true
                                        text: modelData.label || "Subtitle"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: modelData.selected ? Font.Bold : Font.Normal
                                        color: Theme.text
                                        elide: Text.ElideRight
                                    }
                                    Text {
                                        visible: !!modelData.selected
                                        text: "On"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.goldBright
                                    }
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        var disabling = !!modelData.selected;
                                        mpv.setSubtitleTrack(disabling ? 0 : modelData.id);
                                        App.prefSubtitleLang = disabling ? "off" : (modelData.lang || "");
                                    }
                                }
                            }
                        }

                        // Audio & Subtitle Sync Delay Steppers (F4)
                        GlassPanel {
                            visible: !App.currentPlayback.is_live
                            width: trCol.width
                            height: syncCol.implicitHeight + 18
                            panelRadius: 12
                            elevation: "tonal"

                            ColumnLayout {
                                id: syncCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 9
                                spacing: 8

                                Text {
                                    text: "AV & SUBTITLE TIMING"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.muted
                                }

                                RowLayout {
                                    Layout.fillWidth: true
                                    Text {
                                        Layout.fillWidth: true
                                        text: "Audio " + (mpv.audioDelay >= 0 ? "+" : "") + mpv.audioDelay.toFixed(2) + "s"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.text
                                    }
                                    GoldButton { text: "-0.1"; variant: "glass"; compact: true; onClicked: mpv.setAudioDelay(mpv.audioDelay - 0.1) }
                                    GoldButton { text: "0"; variant: "glass"; compact: true; onClicked: mpv.setAudioDelay(0.0) }
                                    GoldButton { text: "+0.1"; variant: "glass"; compact: true; onClicked: mpv.setAudioDelay(mpv.audioDelay + 0.1) }
                                }

                                RowLayout {
                                    Layout.fillWidth: true
                                    Text {
                                        Layout.fillWidth: true
                                        text: "Sub " + (mpv.subDelay >= 0 ? "+" : "") + mpv.subDelay.toFixed(1) + "s"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.text
                                    }
                                    GoldButton { text: "-0.5"; variant: "glass"; compact: true; onClicked: mpv.setSubDelay(mpv.subDelay - 0.5) }
                                    GoldButton { text: "0"; variant: "glass"; compact: true; onClicked: mpv.setSubDelay(0.0) }
                                    GoldButton { text: "+0.5"; variant: "glass"; compact: true; onClicked: mpv.setSubDelay(mpv.subDelay + 0.5) }
                                }
                            }
                        }
                    }
                }

                // Drawer Tab 1: Series Episodes Switcher (F4)
                ListView {
                    id: drawerEpisodesList
                    visible: theater.drawerTab === 1
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    clip: true
                    spacing: 8
                    boundsBehavior: Flickable.StopAtBounds
                    model: App.currentPlayback.episodes || []

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    delegate: GlassPanel {
                        readonly property bool isPlayingEp: !!(modelData.best_file && modelData.best_file.msg_id === App.currentPlayback.msg_id)
                        width: ListView.view.width
                        height: 60
                        panelRadius: 11
                        elevation: "tonal"
                        highlighted: isPlayingEp

                        Rectangle {
                            visible: parent.isPlayingEp
                            width: 3
                            anchors.left: parent.left
                            anchors.top: parent.top
                            anchors.bottom: parent.bottom
                            anchors.leftMargin: 3
                            anchors.topMargin: 10
                            anchors.bottomMargin: 10
                            radius: 1.5
                            color: Theme.ctaStart
                        }
                        RowLayout {
                            anchors.fill: parent
                            anchors.margins: 10
                            spacing: 8
                            Text {
                                text: "S" + (modelData.season || 1) + "E" + (modelData.episode || (index + 1))
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                font.weight: Font.Bold
                                color: Theme.goldBright
                            }
                            Column {
                                Layout.fillWidth: true
                                spacing: 2
                                Text {
                                    width: parent.width
                                    text: modelData.name || ("Episode " + (modelData.episode || (index + 1)))
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                                Text {
                                    width: parent.width
                                    text: (modelData.best_file && modelData.best_file.quality_label) || ""
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    color: Theme.muted
                                    elide: Text.ElideRight
                                }
                            }
                            GoldButton {
                                text: (modelData.best_file && modelData.best_file.msg_id === App.currentPlayback.msg_id) ? "Playing" : "Play"
                                variant: (modelData.best_file && modelData.best_file.msg_id === App.currentPlayback.msg_id) ? "gold" : "glass"
                                compact: true
                                onClicked: {
                                    var bf = modelData.best_file;
                                    if (!bf || !bf.stream_url) return;
                                    if (App.sync && App.sync.partyActive && !App.sync.canControlPartyPlayback) {
                                        App.showToast("Only the Watch Party host can switch episodes");
                                        return;
                                    }
                                    if (App.sync && App.sync.partyActive && App.sync.canControlPartyPlayback) {
                                        var sNum = Number(modelData.season || 1);
                                        var eNum = Number(modelData.episode || (index + 1));
                                        var ql = bf.quality_label || "";
                                        var sub = "S" + String(sNum).padStart(2, '0') + "E" + String(eNum).padStart(2, '0') + (ql ? (" \u2022 " + ql) : "");
                                        App.sync.sendPartyMediaChange({
                                            title: App.currentPlayback.title || "",
                                            subtitle: sub,
                                            poster_url: App.currentPlayback.poster_url || "",
                                            title_id: App.currentPlayback.title_id || 0,
                                            msg_id: bf.msg_id || 0,
                                            live_channel_id: "",
                                            stream_url: bf.stream_url || "",
                                            media_type: "series",
                                            position_ms: 0,
                                            playing: true,
                                            speed: mpv.speed || 1.0
                                        });
                                    }
                                    App.playEpisodeItem(modelData);
                                }
                            }
                        }
                    }
                }

                // Drawer Tab 2: Watch Party & Device Handoff (F1)
                ColumnLayout {
                    visible: theater.drawerTab === 2
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    spacing: 10

                    GlassPanel {
                        Layout.fillWidth: true
                        Layout.preferredHeight: partyCtrlCol.implicitHeight + 20
                        panelRadius: 13
                        elevation: "tonal"
                        highlighted: !!(App.sync && App.sync.partyActive)

                        ColumnLayout {
                            id: partyCtrlCol
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.top: parent.top
                            anchors.margins: 10
                            spacing: 8

                            ColumnLayout {
                                Layout.fillWidth: true
                                visible: !!(App.sync && App.sync.partyActive)
                                spacing: 7

                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 6
                                    Text {
                                        Layout.fillWidth: true
                                        text: "ROOM " + (App.sync ? App.sync.partyCode : "")
                                        font.family: Theme.fontMono
                                        font.pixelSize: 14
                                        font.weight: Font.Black
                                        color: Theme.goldBright
                                        elide: Text.ElideRight
                                    }
                                    GoldButton {
                                        text: "Copy Code"
                                        variant: "glass"
                                        compact: true
                                        onClicked: if (App.sync && App.sync.partyCode) theater.copyTextToClipboard(App.sync.partyCode)
                                    }
                                    GoldButton {
                                        text: "Leave"
                                        variant: "danger"
                                        compact: true
                                        onClicked: if (App.sync) App.sync.leaveWatchParty()
                                    }
                                }

                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 8
                                    Text {
                                        Layout.fillWidth: true
                                        text: "Hosted by " + ((App.sync && App.sync.partyRoom && App.sync.partyRoom.host_name) ? App.sync.partyRoom.host_name : "Host")
                                        textFormat: Text.PlainText
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.textSub
                                        elide: Text.ElideRight
                                    }
                                    Text {
                                        text: (App.sync ? App.sync.partyMembers : 1) + " watching"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.okGreen
                                    }
                                }

                                // Host Playback Authority Toggle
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

                                // Guest Synced Indicator + Re-Sync Button
                                RowLayout {
                                    visible: !!(App.sync && !App.sync.isPartyHost)
                                    Layout.fillWidth: true
                                    spacing: 8
                                    Text {
                                        Layout.fillWidth: true
                                        text: (App.sync && App.sync.allowGuestControl) ? "Guest Control Enabled" : "Synced to Host"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: Font.DemiBold
                                        color: (App.sync && App.sync.allowGuestControl) ? Theme.goldBright : Theme.okGreen
                                        elide: Text.ElideRight
                                    }
                                    GoldButton {
                                        text: "Re-Sync"
                                        iconName: "refresh"
                                        variant: "glass"
                                        compact: true
                                        onClicked: if (App.sync) App.sync.requestPartySync()
                                    }
                                }

                                // Floating Chat Bubble Mute Toggle
                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 8
                                    Text {
                                        Layout.fillWidth: true
                                        text: "Mute Chat Overlay"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        color: Theme.muted
                                    }
                                    Switch {
                                        checked: !!(App.sync && App.sync.partyChatMuted)
                                        onToggled: if (App.sync) App.sync.partyChatMuted = checked
                                    }
                                }
                            }

                            ColumnLayout {
                                Layout.fillWidth: true
                                visible: !(App.sync && App.sync.partyActive)
                                spacing: 8
                                GoldButton {
                                    Layout.fillWidth: true
                                    text: (App.sync && App.sync.partyBusy) ? "Starting Room..." : "Host Watch Party"
                                    iconName: "users"
                                    compact: true
                                    onClicked: theater.hostCurrentParty()
                                }
                                GoldButton {
                                    Layout.fillWidth: true
                                    text: "Join by Code or Link..."
                                    iconName: "search"
                                    variant: "ghost"
                                    compact: true
                                    onClicked: theater.openJoinPartyRequested()
                                }
                            }

                            GoldButton {
                                Layout.fillWidth: true
                                text: "Continue on Phone / Web"
                                iconName: "device"
                                variant: "glass"
                                compact: true
                                onClicked: App.sendVideoHandoff(Math.round(mpv.position * 1000))
                            }
                        }
                    }

                    ListView {
                        id: partyChatList
                        visible: !!(App.sync && App.sync.partyActive)
                        Layout.fillWidth: true
                        Layout.fillHeight: true
                        clip: true
                        spacing: 6
                        boundsBehavior: Flickable.StopAtBounds
                        model: App.sync ? App.sync.partyChat : []

                        onCountChanged: {
                            if (count > 0) {
                                Qt.callLater(function() {
                                    if (partyChatList.count > 0) {
                                        partyChatList.positionViewAtEnd();
                                    }
                                });
                            }
                        }

                        ScrollBar.vertical: ScrollBar {
                            policy: ScrollBar.AsNeeded
                            width: 6
                        }

                        delegate: Rectangle {
                            width: ListView.view ? ListView.view.width - 6 : 240
                            height: chatMsgCol.implicitHeight + 12
                            radius: 10
                            color: Theme.glass
                            border.width: 1
                            border.color: Theme.borderSoft

                            Column {
                                id: chatMsgCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 6
                                spacing: 2

                                Text {
                                    width: parent.width
                                    text: (modelData && modelData.sender_name) ? String(modelData.sender_name) : "Guest"
                                    textFormat: Text.PlainText
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                    elide: Text.ElideRight
                                }

                                Text {
                                    width: parent.width
                                    text: (modelData && modelData.message) ? String(modelData.message) : ""
                                    textFormat: Text.PlainText
                                    wrapMode: Text.WordWrap
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.text
                                }
                            }
                        }
                    }

                    RowLayout {
                        visible: !!(App.sync && App.sync.partyActive)
                        Layout.fillWidth: true
                        spacing: 6
                        TextField {
                            id: partyChatInput
                            Layout.fillWidth: true
                            Layout.preferredHeight: 34
                            placeholderText: "Message room..."
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.text
                            placeholderTextColor: Theme.muted
                            background: Rectangle {
                                radius: 10
                                color: Theme.glass
                                border.width: 1
                                border.color: Theme.border
                            }
                            onAccepted: {
                                if (App.sync && text.trim().length > 0) {
                                    App.sync.sendPartyChat(text);
                                    text = "";
                                }
                            }
                        }
                        GoldButton {
                            text: "Send"
                            compact: true
                            onClicked: {
                                if (App.sync && partyChatInput.text.trim().length > 0) {
                                    App.sync.sendPartyChat(partyChatInput.text);
                                    partyChatInput.text = "";
                                }
                            }
                        }
                    }
                }

                ListView {
                    id: savedDrawerList
                    visible: theater.drawerTab === 3
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    clip: true
                    spacing: 10
                    boundsBehavior: Flickable.StopAtBounds
                    model: App.downloads.tasksModel

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    SmoothScrollBehavior {
                        target: savedDrawerList
                        wheelStepPx: 140
                    }

                    delegate: GlassPanel {
                        readonly property string dlId: (typeof model !== "undefined" && model && model.id) ? String(model.id) : ""
                        readonly property string dlTitle: (typeof model !== "undefined" && model && model.title) ? String(model.title) : ""
                        readonly property string dlFileName: (typeof model !== "undefined" && model && model.file_name) ? String(model.file_name) : ""
                        readonly property string dlStatus: (typeof model !== "undefined" && model && model.status) ? String(model.status) : ""
                        readonly property double dlTotalBytes: (typeof model !== "undefined" && model && model.total_bytes) ? Number(model.total_bytes) : 0
                        readonly property double dlSpeedBps: (typeof model !== "undefined" && model && model.speed_bps) ? Number(model.speed_bps) : 0
                        readonly property real dlProgress: (typeof model !== "undefined" && model && model.progress) ? Number(model.progress) : 0

                        width: ListView.view ? ListView.view.width : 260
                        height: 98
                        panelRadius: 12
                        elevation: "tonal"

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.margins: 10
                            spacing: 6

                            Text {
                                Layout.fillWidth: true
                                text: dlFileName || dlTitle
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Bold
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            Text {
                                Layout.fillWidth: true
                                text: dlStatus === "completed"
                                      ? "Ready Offline \u2022 " + App.formatBytes(dlTotalBytes)
                                      : (Math.round(dlProgress * 100) + "% \u2022 " + App.formatBytes(dlSpeedBps) + "/s")
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                color: dlStatus === "completed" ? Theme.okGreen : Theme.goldBright
                            }

                            Rectangle {
                                Layout.fillWidth: true
                                implicitHeight: 5
                                Layout.preferredHeight: 5
                                radius: 2.5
                                color: Theme.border
                                Rectangle {
                                    height: parent.height
                                    radius: 2.5
                                    width: parent.width * Math.max(0.0, Math.min(1.0, dlProgress))
                                    gradient: Gradient {
                                        orientation: Gradient.Horizontal
                                        GradientStop { position: 0.0; color: Theme.ctaStart }
                                        GradientStop { position: 1.0; color: Theme.ctaEnd }
                                    }
                                }
                            }

                            Row {
                                spacing: 6
                                GoldButton {
                                    visible: dlStatus === "downloading"
                                    text: "Pause"
                                    variant: "glass"
                                    compact: true
                                    onClicked: if (dlId !== "") App.downloads.pause(dlId)
                                }
                                GoldButton {
                                    visible: dlStatus === "paused" || dlStatus === "failed"
                                    text: "Resume"
                                    variant: "glass"
                                    compact: true
                                    onClicked: if (dlId !== "") App.downloads.resume(dlId)
                                }
                                GoldButton {
                                    visible: dlStatus === "completed"
                                    text: "Play"
                                    iconName: "play"
                                    compact: true
                                    onClicked: if (dlId !== "") App.playOfflineFile(dlId)
                                }
                                GoldButton {
                                    text: "Folder"
                                    variant: "glass"
                                    compact: true
                                    onClicked: if (dlId !== "") App.downloads.revealInExplorer(dlId)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
