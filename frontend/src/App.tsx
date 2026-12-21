import { useEffect, useLayoutEffect, useState } from 'react';
import { AlertCircle, X } from 'lucide-react';
import { InstagramResults } from './components/instagram/InstagramResults';
import { InstagramRunPanel } from './components/instagram/InstagramRunPanel';
import { ResultSummary } from './components/ResultSummary';
import { RunHistory } from './components/RunHistory';
import { SearchHeader, type ViewMode } from './components/SearchHeader';
import { useHashtagTracker } from './hooks/useHashtagTracker';
import { useInstagramRun } from './hooks/useInstagramRun';
import type { EnginePlatform } from './types';
import { isEnginePlatform } from './utils/engine';

export function App() {
  const [viewMode, setViewMode] = useState<ViewMode>('simple');
  const [engineRevision, setEngineRevision] = useState(0);

  const {
    enabledPlatforms,
    isBootstrapping,
    activePlatform,
    displayedPlatform,
    isPlatformFading,
    selectPlatform,
    trackedTags,
    selectedTag,
    summary,
    isSubmitting,
    errorMsg,
    activeRateLimit,
    cooldownSeconds,
    resetSeconds,
    fetchTikTok,
    selectTag,
    refreshEngineTags,
    clearError,
  } = useHashtagTracker();

  const showEngine = isEnginePlatform(displayedPlatform);
  const enginePlatform: EnginePlatform = displayedPlatform === 'facebook' ? 'facebook' : 'instagram';
  const engineReady = showEngine && activePlatform === displayedPlatform && !isBootstrapping;
  const bumpEngineRevision = () => setEngineRevision((revision) => revision + 1);
  // One hook per engine platform, so switching tabs never mixes their runs.
  const instagramEngine = useInstagramRun(engineReady && enginePlatform === 'instagram', bumpEngineRevision, 'instagram');
  const facebookEngine = useInstagramRun(engineReady && enginePlatform === 'facebook', bumpEngineRevision, 'facebook');
  const engine = enginePlatform === 'facebook' ? facebookEngine : instagramEngine;
  const engineRunId = engine.detail?.run.id;
  const engineRunTag = engine.detail?.run.hashtag;
  const engineHistoryKey = selectedTag === engineRunTag
    ? `${engineRevision}:${engineRunId}:${engine.status}`
    : String(engineRevision);

  // A layout effect, so a run that is just started or restored never paints
  // one frame as if another hashtag were picked (its panel would flicker).
  useLayoutEffect(() => {
    if (engineReady && engineRunId && engineRunTag) selectTag(engineRunTag);
  }, [engineReady, engineRunId, engineRunTag, selectTag]);

  useEffect(() => {
    if (engineReady && engineRunId !== undefined) void refreshEngineTags(enginePlatform);
  }, [engineReady, enginePlatform, engineRunId, engineRevision, refreshEngineTags]);

  const startEngine = (tag: string) => {
    if ((engine.status === 'queued' || engine.status === 'running') &&
        engineRunTag === tag.toLowerCase()) {
      selectTag(engineRunTag);
      return;
    }
    void engine.start(tag);
  };

  // Picking a hashtag also moves the run panel to that hashtag's run when it
  // is queued or running: several runs can be running at once.
  const pickTag = (tag: string) => {
    selectTag(tag);
    if (activePlatform === 'facebook') facebookEngine.follow(tag);
    else if (activePlatform === 'instagram') instagramEngine.follow(tag);
  };

  // The run panel belongs to the run's hashtag: picking another chip hides it,
  // while the run goes on and picking its chip again shows it.
  const showRunPanel = !engineRunTag || !selectedTag || selectedTag === engineRunTag;

  // Instagram and Facebook always use the compact view (the narrow page): there
  // the full view only widened it. TikTok keeps the person's choice.
  const shownViewMode: ViewMode = isEnginePlatform(displayedPlatform) ? 'simple' : viewMode;
  const isDetailed = shownViewMode === 'detailed';

  return (
    <div className="relative min-h-screen overflow-x-clip bg-[#EEF2F7] px-4 py-10 text-zinc-950 sm:py-12">
      <div aria-hidden="true" className="pointer-events-none fixed inset-0 z-0 overflow-hidden">
        <div className="absolute inset-0 bg-[linear-gradient(180deg,rgba(255,255,255,0.62)_0%,rgba(238,242,247,0.35)_50%,rgba(226,232,240,0.45)_100%)]" />

        <div
          className={`absolute inset-0 transition-opacity duration-700 ${
            !isBootstrapping && activePlatform === 'instagram' ? 'opacity-100' : 'opacity-0'
          }`}
        >
          <div className="absolute -top-28 left-[12%] h-[500px] w-[500px] rounded-full bg-[radial-gradient(circle,rgba(244,114,182,0.3)_0%,rgba(244,114,182,0)_70%)] blur-3xl" />
          <div className="absolute top-[16%] right-[10%] h-[480px] w-[480px] rounded-full bg-[radial-gradient(circle,rgba(251,146,60,0.26)_0%,rgba(251,146,60,0)_70%)] blur-3xl" />
          <div className="absolute bottom-[-110px] left-[34%] h-[460px] w-[460px] rounded-full bg-[radial-gradient(circle,rgba(167,139,250,0.26)_0%,rgba(167,139,250,0)_70%)] blur-3xl" />
        </div>

        <div
          className={`absolute inset-0 transition-opacity duration-700 ${
            !isBootstrapping && activePlatform === 'facebook' ? 'opacity-100' : 'opacity-0'
          }`}
        >
          <div className="absolute -top-28 left-[16%] h-[520px] w-[520px] rounded-full bg-[radial-gradient(circle,rgba(59,130,246,0.3)_0%,rgba(59,130,246,0)_70%)] blur-3xl" />
          <div className="absolute top-[18%] right-[12%] h-[460px] w-[460px] rounded-full bg-[radial-gradient(circle,rgba(56,189,248,0.26)_0%,rgba(56,189,248,0)_70%)] blur-3xl" />
          <div className="absolute bottom-[-100px] left-[30%] h-[440px] w-[440px] rounded-full bg-[radial-gradient(circle,rgba(99,102,241,0.22)_0%,rgba(99,102,241,0)_70%)] blur-3xl" />
        </div>

        <div
          className={`absolute inset-0 transition-opacity duration-700 ${
            !isBootstrapping && activePlatform === 'tiktok' ? 'opacity-100' : 'opacity-0'
          }`}
        >
          <div className="absolute -top-28 left-[12%] h-[500px] w-[500px] rounded-full bg-[radial-gradient(circle,rgba(37,244,238,0.3)_0%,rgba(37,244,238,0)_70%)] blur-3xl" />
          <div className="absolute top-[20%] right-[10%] h-[480px] w-[480px] rounded-full bg-[radial-gradient(circle,rgba(254,44,85,0.23)_0%,rgba(254,44,85,0)_70%)] blur-3xl" />
          <div className="absolute bottom-[-100px] left-[34%] h-[460px] w-[460px] rounded-full bg-[radial-gradient(circle,rgba(148,163,184,0.25)_0%,rgba(148,163,184,0)_70%)] blur-3xl" />
        </div>
      </div>

      {!isBootstrapping && (
        <main
          className={`ease-smooth relative z-10 mx-auto w-full space-y-6 transition-[max-width] duration-300 ${
            isDetailed ? 'max-w-5xl' : 'max-w-xl'
          }`}
        >
          <SearchHeader
            enabledPlatforms={enabledPlatforms}
            activePlatform={activePlatform}
            displayedPlatform={displayedPlatform}
            isPlatformFading={isPlatformFading}
            viewMode={shownViewMode}
            showViewMode={!isEnginePlatform(activePlatform)}
            isSubmitting={isEnginePlatform(activePlatform)
              ? (activePlatform === 'facebook' ? facebookEngine : instagramEngine).status === 'starting'
              : isSubmitting}
            selectedTag={selectedTag}
            trackedTags={trackedTags}
            rateLimit={activeRateLimit}
            cooldownSeconds={cooldownSeconds}
            resetSeconds={resetSeconds}
            onSelectPlatform={selectPlatform}
            onChangeViewMode={setViewMode}
            onSelectTag={pickTag}
            onStartEngine={startEngine}
            onFetchTikTok={fetchTikTok}
          />

        {errorMsg && (
          <div className="animate-panel-in glass-alert-error flex items-center justify-between gap-3 rounded-2xl px-4 py-3 text-xs text-rose-800">
            <div className="flex items-center gap-2">
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span>{errorMsg}</span>
            </div>
            <button
              type="button"
              onClick={clearError}
              aria-label="Tutup pesan"
              className="rounded p-0.5 opacity-60 transition-opacity hover:opacity-100"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        )}

        <div
          className={`platform-fade-stage space-y-4 ${
            isPlatformFading ? 'platform-fade-out' : 'platform-fade-in'
          }`}
        >
          {showEngine ? (
            <>
              {showRunPanel && <InstagramRunPanel
                key={enginePlatform}
                platform={enginePlatform}
                status={engine.status}
                detail={engine.detail}
                errorMsg={engine.errorMsg}
                stopStatus={engine.stopStatus}
                finishSearchState={engine.finishSearchState}
                onStop={engine.stop}
                onFinishSearch={engine.finishSearch}
                onRestart={startEngine}
                onRetry={engine.retry}
                onDismiss={engine.dismiss}
              />}
              {selectedTag && (
                <InstagramResults
                  key={`${enginePlatform}:${selectedTag}`}
                  platform={enginePlatform}
                  tag={selectedTag}
                  detailed={isDetailed}
                  reloadKey={engineRevision}
                  historyKey={engineHistoryKey}
                  showTotal={engine.status !== 'succeeded' || selectedTag !== engineRunTag}
                  onMonitor={(id) => {
                    if (engine.status !== 'starting' && (id !== engineRunId || engine.status === 'error')) {
                      engine.monitor(id);
                    }
                  }}
                />
              )}
            </>
          ) : summary && (
            // TikTok: an aggregate count, with its check history in the detailed view.
            <div key={viewMode} className="animate-fade-in space-y-4">
              <ResultSummary
                key={`${displayedPlatform}:${viewMode}`}
                activePlatform={displayedPlatform}
                viewMode={viewMode}
                summary={summary}
                isRefreshing={isSubmitting}
                isCoolingDown={cooldownSeconds > 0}
                onRefreshTikTok={(tag) => fetchTikTok(tag, true)}
              />

              {isDetailed && (
                <section className="glass-card overflow-hidden rounded-[28px]">
                  <div className="border-b border-zinc-900/[0.06] px-6 py-3.5">
                    <span className="text-xs font-medium text-zinc-700">Riwayat Pengecekan</span>
                  </div>
                  <RunHistory runs={summary.runHistory} />
                </section>
              )}
            </div>
          )}
        </div>
      </main>
      )}
    </div>
  );
}

export default App;
