import QtQuick

// Attaches vsync-locked FrameAnimation smooth wheel scrolling directly to any vertical Flickable
// via WheelHandler.parent so nested lists always receive wheel events before outer ScrollViews.
Item {
    id: scroller
    width: 0
    height: 0
    property Flickable target: null
    property var chainTarget: null
    property real wheelStepPx: 165
    property real smoothingRate: 17.5
    readonly property bool scrolling: scrollFrame.running || scrollCooldown.running
    property real _targetY: 0

    Component.onDestruction: {
        if (scrollFrame.running) scrollFrame.stop();
        wheelHandler.enabled = false;
        wheelHandler.parent = scroller;
    }

    Timer {
        id: scrollCooldown
        interval: 110
    }

    function stopScrollAnim() {
        if (scrollFrame.running) scrollFrame.stop();
        if (scroller.target) scroller._targetY = scroller.target.contentY;
    }

    Connections {
        target: scroller.target
        function onDraggingVerticallyChanged() {
            if (scroller.target && scroller.target.draggingVertically) {
                scroller.stopScrollAnim();
            }
        }
        function onContentHeightChanged() {
            if (!scroller.target) return;
            var minY = scroller.target.originY - scroller.target.topMargin;
            var maxY = Math.max(minY, scroller.target.originY + scroller.target.contentHeight + scroller.target.bottomMargin - scroller.target.height);
            if (scroller._targetY > maxY) {
                scroller._targetY = maxY;
            }
            if (scroller.target.contentY > maxY && !scroller.target.draggingVertically) {
                scroller.stopScrollAnim();
                scroller.target.contentY = maxY;
            }
        }
    }

    onTargetChanged: {
        if (target) {
            target.boundsBehavior = Flickable.StopAtBounds;
            target.flickDeceleration = 2400;
            target.maximumFlickVelocity = 3600;
            // Subpixel positioning eliminates 1px rounding judder during high-DPI smooth glides
            target.pixelAligned = false;
            scroller._targetY = target.contentY;
        }
    }

    function _delegateToChain(event) {
        if (scroller.chainTarget && scroller.chainTarget !== scroller && scroller.chainTarget.enabled) {
            scroller.chainTarget.handleWheelEvent(event);
            return;
        }
        event.accepted = false;
    }

    function handleWheelEvent(event) {
        var flick = scroller.target;
        var minY = flick ? (flick.originY - flick.topMargin) : 0;
        var maxY = flick ? Math.max(minY, flick.originY + flick.contentHeight + flick.bottomMargin - flick.height) : 0;
        if (!flick || maxY <= minY + 1) {
            scroller._delegateToChain(event);
            return;
        }
        if (Math.abs(event.angleDelta.x) > Math.abs(event.angleDelta.y)) {
            event.accepted = false;
            return;
        }

        // Precision touchpad sends per-pixel deltas: track 1:1 with zero artificial lag
        if (event.pixelDelta && Math.abs(event.pixelDelta.y) > 0) {
            if (scrollFrame.running) scrollFrame.stop();
            var pxNext = Math.max(minY, Math.min(maxY, flick.contentY - event.pixelDelta.y));
            if (Math.abs(pxNext - flick.contentY) < 0.5) {
                scroller._delegateToChain(event);
                return;
            }
            flick.contentY = pxNext;
            scroller._targetY = pxNext;
            scrollCooldown.restart();
            event.accepted = true;
            return;
        }

        var dy = event.angleDelta.y;
        if (dy === 0) {
            event.accepted = false;
            return;
        }

        var scaledStep = Math.max(scroller.wheelStepPx, Math.round(flick.height * 0.21));
        var step = (-dy / 120.0) * scaledStep;
        var baseY = scrollFrame.running ? scroller._targetY : flick.contentY;
        var nextTarget = Math.max(minY, Math.min(maxY, baseY + step));

        // Let outer SmoothScrollBehavior take over smoothly only when pinned at bound in that direction
        if (Math.abs(nextTarget - flick.contentY) < 0.5 && !scrollFrame.running) {
            scroller._delegateToChain(event);
            return;
        }

        scroller._targetY = nextTarget;
        if (!scrollFrame.running) {
            scrollFrame.start();
        }
        scrollCooldown.restart();
        event.accepted = true;
    }

    WheelHandler {
        id: wheelHandler
        parent: scroller.target ? scroller.target : scroller
        enabled: scroller.enabled && scroller.target !== null
        acceptedDevices: PointerDevice.Mouse | PointerDevice.TouchPad
        orientation: Qt.Vertical

        onWheel: function(event) {
            scroller.handleWheelEvent(event);
        }
    }

    FrameAnimation {
        id: scrollFrame
        running: false
        onTriggered: {
            var flick = scroller.target;
            if (!flick || flick.draggingVertically) {
                stop();
                return;
            }
            var diff = scroller._targetY - flick.contentY;
            if (Math.abs(diff) < 0.35) {
                flick.contentY = scroller._targetY;
                stop();
                scrollCooldown.restart();
                return;
            }
            var dt = Math.min(0.05, Math.max(0.001, frameTime));
            var factor = 1.0 - Math.exp(-scroller.smoothingRate * dt);
            flick.contentY += diff * factor;
        }
    }
}
