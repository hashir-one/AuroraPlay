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
    void localFailoverProxyMultiServerStripingAndHedging();
    void mpvAndVlcCallbackGateAndApiReceiverSafety();
    void downloadManagerListModelAndRangeResilience();
    void desktopUpdaterStreamingSha256Verification();
    void watchPartyV2ProtocolSyncAndChatGuards();
    void nestedSmoothScrollWheelRouting();
    void mp3Id3TagWriterAndFat32Sanitization();
    void mp3ExporterNamingDrivesAndTranscode();
    void songDeduplicatorAndContinuationNumbering();
    void playlistImportParsersAndMatchScorer();
    void spotifyClientOnDemandFallbackAndStudioFlow();
    void continueWatchingHydratesSeriesEpisodesAndNext();
    void dpapiVaultAndPairingBundleRoundTrip();
    void localFailoverProxyThreeWayPersonalRouting();
    void personalChannelControllerMetaAndReadyParser();
    void driveControllerIsolationConfigAndMeta();
};
