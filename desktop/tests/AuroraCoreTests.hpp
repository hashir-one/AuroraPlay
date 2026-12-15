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
    void liveChannelSequenceDropsStaleResponse();
    void profileSwitchDisablesAutoSelectUntilResumed();
};
