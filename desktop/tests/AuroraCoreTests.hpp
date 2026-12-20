#pragma once

#include <QObject>

class AuroraCoreTests : public QObject {
    Q_OBJECT

private slots:
    void configStorePersistenceAndNormalization();
    void apiJsonParsingNormalizesRelativeMediaUrls();
    void apiErrorFormattingHandlesPlayHostAndJson();
    void downloadSegmentPlanningAndFilenameSanitization();
    void versionComparisonLogic();
    void localFailoverProxyRecoversOnMidStreamDrop();
    void thumbnailProviderHandlesConcurrentCancelAndAtomicCache();
    void thumbnailProviderMemoryLruServesInstantHits();
    void liveChannelSequenceDropsStaleResponse();
    void catalogAndQuickSearchIsolationAndSequence();
    void titleDetailSequenceClearsStaleMetadata();
    void profileSwitchDisablesAutoSelectUntilResumed();
    void playerCumulativeSeekAndBrightnessClamping();
    void configStoreVolumeDebounceDoesNotDropFinalValue();
    void downloadManagerOffThreadSegmentPlanAndState();
    void serverInfoUpdatesMusicAvailabilityAndController();
    void desktopUpdaterPrefersMsiAndDetectsHeaders();
    void musicEqualizerFilterAndLrcParser();
    void musicControllerPersistenceAndFailover();
    void musicSearchRadioAndOnboarding();
    void audioSpectrumFftAndBandIsolation();
    void proxyPrefetchRamHitAnd416RangeHandling();
    void realtimeSseParserAndTrackPrefsAndHandoff();
};
