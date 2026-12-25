import * as dotenv from 'dotenv';
import * as fs from 'node:fs';
import * as path from 'node:path';
import type {
  AgentStatus,
  RunnerCallbacks,
  RunnerConfig
} from './types.js';
import type { ContextMessage } from './context/types.js';
import type { WorkstationInfo } from './context/types.js';
import {
  BackgroundJobs,
  createTools,
  LanguageServers,
  MAIN_SESSION_TOOLS,
  type BrowserDriver
} from './tools/index.js';
import { ContextAssembler } from './context/index.js';
import { AgentLoopEngine, type ToolDefinition } from './loop/engine.js';
import { PiStepAdapter } from './loop/adapter.js';
import { McpManager, DEFAULT_MCP_CONFIG_PATH, type McpManagerOptions } from './mcp/manager.js';
import {
  createSubagentTool,
  SubagentRegistry,
  SubagentRunner,
  type SubagentToolExecutor
} from './subagent/index.js';
import type { StepModelCaller } from './loop/types.js';
import { AutoReviewer } from './review/reviewer.js';
import type { AutoReviewMode, PermissionGate } from './review/types.js';
import { discoverSkills, type AgentSkill } from './skills/index.js';
import {
  SessionManager,
  SessionMetadataGenerator,
  deriveTitleFromPrompt,
  findMostRecentSession,
  listSessions,
  resolveSessionFile,
  sessionSummary,
  sessionTitle,
  type SessionDescriptor,
  type MessageAttachment
} from './session/index.js';
import { PromptHistoryStorage, type PromptHistoryEntry } from './storage/index.js';
import { MemorySynthesizer, type MemoryUpdateResult } from './memory/synthesizer.js';
import {
  DEFAULT_REASONING_EFFORT,
  ModelRouter,
  parseReasoningEffort,
  resolveProviderType,
  type ModelRole,
  type ModelRoute,
  type ProviderType,
  type ReasoningEffort
} from './model/router.js';
import { createPiModel, type PiTarget } from './model/pi.js';
import { estimateContextTokens, modelMetadataFor } from './model/metadata.js';
import {
  createInitialEmotion,
  decayEmotion,
  getEmotionPromptModifier,
  updateEmotionOnInteraction,
  type EmotionState
} from './emotion/engine.js';

/** Default main agent model when neither config nor env supplies one. */
export const DEFAULT_MAIN_MODEL = 'gpt-4o';
/** Default review/tool model; deliberately cheaper than the main model. */
export const DEFAULT_REVIEW_MODEL = 'gpt-4o-mini';

export interface AgentRunnerOptions extends RunnerConfig {
  stepCaller?: StepModelCaller;
  /**
   * Caller for the background title/summary job — the same kind of test seam as
   * `stepCaller`, but for the auxiliary job that (re)writes the session's title
   * and rolling one-sentence summary after every completed turn.
   *
   * Because that job runs after EVERY turn, any injected seam (`stepCaller` or
   * `stepCallerFactory`) replaces the built-in caller chain and leaves the job
   * inert; this option is the only way to make it run under test. Without that
   * separation a call-counting fixture would also record this job's calls and
   * shift the indices its scripted main-loop steps are matched against.
   */
  metadataCaller?: StepModelCaller;
  /**
   * Reasoning effort applied to routes that name none — the console-level
   * counterpart of `OPENAI_REASONING_EFFORT`, and the same shape as
   * `modelName` / `apiKey`: an explicit option wins over the environment.
   *
   * Still subject to the router's capability check, so it reaches a thinking
   * model and leaves a non-reasoning one untouched. A per-role
   * `reasoningEffort` (constructor `modelRoutes` or `setModel`) is an explicit
   * instruction and wins over this.
   */
  defaultReasoningEffort?: ReasoningEffort;
  /**
   * Review/tool model caller. When omitted the runner builds a dedicated
   * adapter for `reviewModelName`. Injecting only `stepCaller` (a test seam)
   * leaves the reviewer rule-and-mode only rather than sharing the main caller.
   * The same auxiliary caller also drives memory extraction.
   */
  reviewModelCaller?: StepModelCaller;
  /** Interactive resolver for AutoReview `ask_user` verdicts (UI Approval Card). */
  permissionGate?: PermissionGate;
  tools?: Record<string, ToolDefinition>;
  /**
   * MCP connection manager. When omitted the runner constructs one from
   * `mcpConfigPath` (default: `~/.superiu/mcp.json`, or none when `null`) with
   * `autoConnect: false`, so no server is spawned until {@link AgentRunner.initMcp}
   * is called. Injecting a manager lets an embedder share one across runners.
   */
  mcpManager?: McpManager;
  /**
   * Path to the MCP JSON config the default manager loads. `null` disables file
   * loading entirely (programmatic-only usage). Ignored when `mcpManager` is set.
   */
  mcpConfigPath?: string | null;
  /**
   * Subagent persona registry. Defaults to a fresh registry with the five
   * built-in specialists.
   */
  subagentRegistry?: SubagentRegistry;
  /** Whether to expose the `subagent` tool. Defaults to true. */
  enableSubagents?: boolean;
  /** Initial per-role routes merged over the default main route. */
  modelRoutes?: Partial<Record<ModelRole, ModelRoute>>;
  /**
   * Per-model reasoning-capability override, forwarded to the router. Returns
   * `undefined` to defer to the built-in allowlist, `true`/`false` to widen or
   * narrow it for models the allowlist does not know about.
   */
  modelReasoningCapable?: (model: string) => boolean | undefined;
  /**
   * Per-model context window ceiling override (in tokens). Returns `undefined`
   * to defer to the built-in metadata table.
   */
  contextLimitFor?: (model: string) => number | undefined;
  /**
   * Builds a step caller for a resolved route. Tests inject this to observe
   * which route a turn actually runs on without touching a real provider.
   */
  stepCallerFactory?: (route: ModelRoute) => StepModelCaller;
}

export interface AgentRunnerStatus {
  sessionId: string;
  sessionFile: string | null;
  /**
   * Whether `sessionFile` exists on disk. False for a draft, which plans a path
   * but writes nothing until its first entry — a shell displaying the path
   * should qualify it rather than claim a log exists.
   */
  sessionPersisted: boolean;
  leafId: string | null;
  messageCount: number;
  state: AgentStatus;
}

/**
 * How full the main model's context window is, for a usage meter.
 *
 * `tokens` is provider-reported whenever a step has run, because that is the
 * only figure that includes the system prompt and tool schemas the caller never
 * enumerated; a resumed session with no step yet falls back to an estimate of
 * the branch, which is coarse but moves the meter off an empty reading.
 */
export interface ContextUsage {
  tokens: number;
  limit: number;
  /** `tokens / limit` as a 0-100 integer. */
  percent: number;
}

export class AgentRunner {
  public status: AgentStatus = 'idle';
  public config: RunnerConfig;
  public session: SessionManager;
  public history: PromptHistoryStorage;
  public assembler: ContextAssembler;
  public engine: AgentLoopEngine;
  public emotion: EmotionState = createInitialEmotion();
  /** Automatic approval gate; `undefined` when auto-review is disabled. */
  public reviewer?: AutoReviewer;
  /** Memory evolution engine over `MEMORY.md` / `USER.md` (`SOUL.md` untouched). */
  public synthesizer: MemorySynthesizer;
  /** Interactive resolver for escalated (`ask_user`) tool calls. */
  public permissionGate?: PermissionGate;
  /**
   * Role→route model registry. `main` is what the chat selector changes; the
   * other roles are the tool/auxiliary models configured in settings.
   */
  public models: ModelRouter;
  /**
   * MCP connection manager. Present always (never `undefined`), so a shell can
   * list/connect servers regardless of whether any tools are currently merged.
   */
  public mcpManager: McpManager;
  /** Registry backing the `subagent` tool. Present even when the tool is disabled. */
  public subagentRegistry: SubagentRegistry;
  /** Commands started in the background. They outlive a turn and end with the runner. */
  private readonly jobs: BackgroundJobs;
  private readonly languageServers = new LanguageServers();
  /** Child-turn executor for the `subagent` tool; `undefined` when disabled. */
  public subagentRunner?: SubagentRunner;
  private currentAbortController: AbortController | null = null;
  /**
   * MCP config file `initMcp()` should load, or `null` to skip file loading
   * (injected manager or explicit opt-out).
   */
  private mcpConfigPath: string | null = null;
  private stepCaller: StepModelCaller;
  /** Credentials a route inherits when it does not carry its own. */
  private providerDefaults: { apiKey: string; baseURL?: string; provider?: string };
  /**
   * Builds a caller from a route. Absent when a `stepCaller` was injected (the
   * test seam), in which case that injected caller stands in for every route.
   */
  private callerFactory?: (route: ModelRoute) => StepModelCaller;
  private contextLimitFor?: (model: string) => number | undefined;
  /**
   * The built-in adapter factory, present only when neither `stepCaller` nor
   * `stepCallerFactory` was injected. Kept apart from `callerFactory`, which
   * also holds an injected factory when a test supplies one: the background
   * metadata job must never route through a test seam (see
   * `scheduleSessionMetadata`).
   */
  private builtinCallerFactory?: (route: ModelRoute) => StepModelCaller;
  /** Opt-in test seam for the background metadata job (see `AgentRunnerOptions`). */
  private metadataCaller?: StepModelCaller;
  /** Monotonic id of the newest metadata job; an older job's replies fail the write guard. */
  private metadataSeq = 0;
  /** The in-flight background metadata job, or `null` when none is running. */
  private metadataInFlight: Promise<void> | null = null;

  constructor(options: AgentRunnerOptions = {}) {
    dotenv.config();
    this.contextLimitFor = options.contextLimitFor;

    const workspaceDir = path.resolve(options.workspaceDir ?? process.cwd());
    this.config = {
      ...options,
      workspaceDir
    };

    // 1. Resolve the active JSONL session: explicit reference, newest for this
    //    workspace, or a brand new file.
    this.session = AgentRunner.resolveSession({
      sessionId: options.sessionId,
      newSession: options.newSession,
      workspaceDir,
      cwd: workspaceDir
    });

    // 2. Prompt history lives in its own SQLite database, decoupled from the tree.
    this.history = new PromptHistoryStorage({
      dbPath: options.historyDbPath ?? path.join(workspaceDir, '.superiu', 'history.db')
    });

    // 3. Context assembler: dynamic workstation + layered memory + branch messages.
    this.assembler = new ContextAssembler({
      session: this.session,
      workspaceDir,
      memoryDir: this.config.memoryDir,
      customInstructions: this.config.customInstructions,
      getPostureModifier: () => getEmotionPromptModifier(this.emotion)
    });

    // 4. Model separation: the main agent model and the (typically cheaper)
    //    review model are resolved independently so AutoReview can run on a
    //    different endpoint/model without touching the agent's own steps.
    //
    //    The review chain deliberately does NOT fall back to
    //    `OPENAI_MODEL_NAME`. A model must never approve its own actions, and a
    //    user who sets only the main model (a very common setup) would
    //    otherwise get a reviewer silently running on that same model and
    //    endpoint. Such a user gets the documented cheap default reviewer
    //    instead, which is exactly what the web console shell resolves
    //    (`OPENAI_REVIEW_MODEL_NAME ?? DEFAULT_REVIEW_MODEL`) — the two shells
    //    agree on one configuration.
    //
    //    A user who names BOTH and happens to name the same string still gets
    //    that one model: an explicit setting is an instruction, not an accident,
    //    and the console has a Settings field for exactly this. The reviewer is
    //    not silently disabled and no warning is raised here — a library must not
    //    write to stderr behind its embedder's back, and every shell already
    //    prints both models in its status output, which is where a human notices
    //    the collision.
    const apiKey = this.config.apiKey || process.env.OPENAI_API_KEY || 'placeholder-key';
    const baseURL = this.config.baseURL || process.env.OPENAI_BASE_URL;
    const provider = this.config.provider || process.env.OPENAI_PROVIDER;
    const modelName =
      this.config.modelName || this.session.header.model || process.env.OPENAI_MODEL_NAME || DEFAULT_MAIN_MODEL;
    const reviewModelName =
      this.config.reviewModelName ||
      process.env.OPENAI_REVIEW_MODEL_NAME ||
      DEFAULT_REVIEW_MODEL;

    this.config.modelName = modelName;
    this.config.reviewModelName = reviewModelName;

    // Reasoning is opt-in via `OPENAI_REASONING_EFFORT`, but the default is to
    // derive an effort for models that accept one. The parameter is rejected
    // with a provider 400 by every non-reasoning model, so the router only
    // attaches it where `supportsReasoningEffort` says the model takes it —
    // which is what lets a thinking main model stream reasoning while a
    // `gpt-4o`/`gpt-4o-mini` pair keeps working untouched. An unparseable value
    // is ignored rather than fatal, so a `.env` typo degrades to the default.
    // An explicit option (the console settings surface) wins over the
    // environment, matching how `modelName` and `apiKey` are resolved.
    const configuredEffort =
      options.defaultReasoningEffort ??
      parseReasoningEffort(this.session.header.reasoningEffort) ??
      parseReasoningEffort(process.env.OPENAI_REASONING_EFFORT);

    // Role→route registry. The main model is the one the chat UI selects at
    // runtime; every other role is a tool/auxiliary model configured in
    // settings, and falls back to the default route when it is not set.
    const defaultRoute: ModelRoute = { model: modelName, apiKey, baseURL, ...(provider ? { provider } : {}) };
    const routes: Partial<Record<ModelRole, ModelRoute>> = {
      review: { model: reviewModelName },
      ...(process.env.OPENAI_MEMORY_MODEL_NAME
        ? { memory: { model: process.env.OPENAI_MEMORY_MODEL_NAME } }
        : {}),
      ...(process.env.OPENAI_TITLE_MODEL_NAME
        ? { title: { model: process.env.OPENAI_TITLE_MODEL_NAME } }
        : {}),
      ...options.modelRoutes
    };
    this.models = new ModelRouter({
      defaultRoute,
      routes,
      // Supplies the effort a route inherits when it names none. It is still
      // subject to the router's capability check, so a reasoning model thinks by
      // default while a `gpt-4o`/`gpt-4o-mini` pair stays unaffected. An
      // explicit per-role `reasoningEffort` is an instruction and always wins.
      defaultReasoningEffort: configuredEffort ?? DEFAULT_REASONING_EFFORT,
      // Embedder-supplied per-model capability override; `undefined` per model
      // defers to the built-in detector.
      modelReasoningCapable: options.modelReasoningCapable
    });
    const mainRoute = this.models.resolve('main');
    if (!this.session.header.model && !this.session.materialized) {
      this.session.updateModel(mainRoute.model, mainRoute.reasoningEffort);
    }
    this.providerDefaults = { apiKey, baseURL, provider };

    // A route may name its own credentials/endpoint; otherwise it inherits the
    // runner-wide defaults so a role only has to name what differs.
    const callerFor = (route: ModelRoute): StepModelCaller => {
      return new PiStepAdapter(AgentRunner.createModel(route, this.providerDefaults), {
        maxTokens: route.maxTokens,
        reasoningEffort: route.reasoningEffort
      });
    };
    // An injected `stepCaller` is the test seam: it stands in for every route
    // and `setModel` cannot swap it for a real provider.
    this.callerFactory = options.stepCallerFactory ?? (options.stepCaller ? undefined : callerFor);
    // `callerFactory` above is the injected factory whenever a test supplies
    // one, so the built-in adapter is remembered separately for the background
    // metadata job, which must never reach a test seam. Absent means "a seam was
    // injected": the job then stays inert unless `metadataCaller` opts it in.
    this.builtinCallerFactory =
      options.stepCaller || options.stepCallerFactory ? undefined : callerFor;
    this.metadataCaller = options.metadataCaller;

    this.stepCaller = options.stepCaller ?? this.buildCaller(this.models.resolve('main'));

    // 5. Tools carry a dynamic abort signal so Ctrl+C tears down the process tree.
    const getSignal = () => this.currentAbortController?.signal;
    this.jobs = new BackgroundJobs({ workspaceDir, spilloverDir: this.config.spilloverDir });
    const baseTools =
      options.tools ||
      createTools({
        workspaceDir,
        spilloverDir: this.config.spilloverDir,
        getSignal,
        jobs: this.jobs,
        languageServers: this.languageServers,
        getPermissionGate: options.permissionGate ? () => this.permissionGate : undefined
      });

    // 5a. MCP: one manager owns every server connection. It starts disconnected
    //     (`autoConnect: false`) so constructing a runner never spawns a child
    //     process; `initMcp()` opts in explicitly. MCP tools are not frozen into
    //     this static map because a server may connect after construction: they
    //     are exposed on demand via `getTools()` and merged into the engine by
    //     `refreshTools()` (called from `initMcp()`), which the loop then executes.
    const mcpOptions: McpManagerOptions = {
      configPath: options.mcpConfigPath,
      autoConnect: false
    };
    this.mcpManager = options.mcpManager ?? new McpManager(mcpOptions);
    // What `initMcp()` should load: an injected manager is owned by its embedder
    // (skip file loading), an explicit `null` opts out, and `undefined` defers to
    // the manager's default. Captured here because a no-argument
    // `loadConfigFile()` re-applies `~/.superiu/mcp.json` even when opted out.
    this.mcpConfigPath =
      options.mcpManager !== undefined
        ? null
        : options.mcpConfigPath === undefined
          ? DEFAULT_MCP_CONFIG_PATH
          : options.mcpConfigPath;

    // 5b. Subagents: a registry plus a child runner that reuses the parent's
    //     tools for the child loop. The executor closes over the engine and
    //     resolves `this.engine` lazily, because the engine is constructed below
    //     and may be rebound on session switches.
    this.subagentRegistry = options.subagentRegistry ?? new SubagentRegistry();
    const enableSubagents = options.enableSubagents !== false;

    if (enableSubagents) {
      const toolExecutor: SubagentToolExecutor = {
        executeTool: async (toolCall, _messages, signal) => {
          const refusal = await this.engine.authorize(toolCall, { signal });
          if (refusal) {
            return { toolCallId: toolCall.id, name: toolCall.name, result: refusal, isError: true };
          }
          const record = await this.engine.executeTool(toolCall);
          return {
            toolCallId: record.toolCallId,
            name: record.name,
            result: record.result,
            isError: record.isError
          };
        }
      };

      this.subagentRunner = new SubagentRunner({
        registry: this.subagentRegistry,
        // Resolve the caller per invocation so a child can run on its own route
        // independently of the parent turn, and so a runtime model switch is
        // observed rather than captured at construction.
        stepCaller: () => this.buildCaller(this.models.resolve('main')),
        toolExecutor,
        // Read per run from the engine, so MCP tools that connected later are included.
        tools: () =>
          Object.fromEntries(
            Object.entries(this.engine.tools).filter(([name]) => !MAIN_SESSION_TOOLS.includes(name))
          ),
        workspaceDir
      });
    }

    // The single tool map the engine executes. The `subagent` tool is merged
    // here; MCP tools are layered on dynamically by `getTools()`.
    const tools: Record<string, ToolDefinition> = { ...baseTools };
    if (this.subagentRunner) {
      tools.subagent = createSubagentTool({
        runner: this.subagentRunner,
        registry: this.subagentRegistry,
        getSignal
      }) as unknown as ToolDefinition;
    }

    // 6. AutoReview gate: rules always run; the review model only sees calls the
    //    rule engine cannot classify. Tests can inject a mock review caller.
    //    The reviewer gets its OWN caller on the `review` route — never the main
    //    loop model, which must not approve its own actions.
    const autoReviewEnabled =
      this.config.autoReview ?? (process.env.SUPERIU_AUTO_REVIEW ?? '1') !== '0';
    this.config.autoReview = autoReviewEnabled;
    this.config.autoApprove =
      this.config.autoApprove ?? (process.env.SUPERIU_AUTO_APPROVE !== '0');
    this.config.autoReviewMode =
      this.config.autoReviewMode ??
      (process.env.SUPERIU_AUTO_REVIEW_MODE === 'strict' ? 'strict' : 'lenient');

    const reviewCaller =
      options.reviewModelCaller ??
      (options.stepCaller ? undefined : this.buildCaller(this.models.resolve('review')));
    // Memory extraction is a separate auxiliary job; it runs on the `memory`
    // route rather than borrowing the reviewer's caller.
    const memoryCaller = options.stepCaller
      ? undefined
      : this.buildCaller(this.models.resolve('memory'));

    if (autoReviewEnabled) {
      // The review model must never be the main agent's caller: sharing one
      // caller would consume main-loop steps and collapse the separation.
      this.reviewer = new AutoReviewer({
        modelCaller: reviewCaller,
        rulesOnly: reviewCaller === undefined,
        mode: this.config.autoReviewMode,
        autoApprove: this.config.autoApprove,
        workspaceDir
      });
    }

    // 6b. Memory evolution: model-guided when an auxiliary caller exists (a real
    //     adapter or an injected one), deterministic keyword extraction otherwise.
    this.synthesizer = new MemorySynthesizer({ modelCaller: memoryCaller });

    // 7. The loop engine is the sole tool executor.
    this.permissionGate = options.permissionGate;
    this.engine = new AgentLoopEngine({
      session: this.session,
      assembler: this.assembler,
      stepCaller: this.stepCaller,
      tools,
      reviewer: this.reviewer,
      permissionGate: this.permissionGate,
      workspaceDir,
      modelRouter: this.models,
      createStepCaller: (route) => this.buildCaller(route)
    });
  }

  private static resolveSession(params: {
    sessionId?: string;
    newSession?: boolean;
    workspaceDir: string;
    cwd: string;
  }): SessionManager {
    if (params.sessionId) {
      const resolved = resolveSessionFile(params.sessionId, params.cwd, params.workspaceDir);
      if (resolved) {
        return SessionManager.open(resolved);
      }
      return SessionManager.create({ workspaceDir: params.workspaceDir, cwd: params.cwd });
    }

    if (!params.newSession) {
      const recent = findMostRecentSession(params.cwd, params.workspaceDir);
      if (recent) {
        return SessionManager.open(recent);
      }
    }

    return SessionManager.create({ workspaceDir: params.workspaceDir, cwd: params.cwd });
  }

  private setStatus(newStatus: AgentStatus, callbacks?: RunnerCallbacks): void {
    if (this.status !== newStatus) {
      this.status = newStatus;
      callbacks?.onStatusChange?.(newStatus);
    }
  }

  public getSessionId(): string {
    return this.session.getSessionId();
  }

  public getSessionFile(): string | null {
    return this.session.getFilePath();
  }

  public getLeafId(): string | null {
    return this.session.getLeafId();
  }

  public getStatus(): AgentRunnerStatus {
    return {
      sessionId: this.session.getSessionId(),
      sessionFile: this.session.getFilePath(),
      sessionPersisted: this.session.materialized,
      leafId: this.session.getLeafId(),
      messageCount: this.session.buildSessionContext().length,
      state: this.status
    };
  }

  public getWorkstation(): WorkstationInfo {
    return this.assembler.promptBuilder.workstationInfo();
  }

  /** The MCP connection manager (never `undefined`). */
  public getMcpManager(): McpManager {
    return this.mcpManager;
  }

  /** The subagent registry backing the `subagent` tool. */
  public getSubagentRegistry(): SubagentRegistry {
    return this.subagentRegistry;
  }

  /**
   * Load the MCP config, connect every enabled server, and refresh the engine's
   * tool map with the resulting tools.
   *
   * A runner built with `mcpConfigPath: null` skips file loading entirely (the
   * manager carries no default path), so this only connects programmatically
   * registered servers. Safe to call repeatedly and safe to skip: a runner with
   * no MCP servers is fully functional. Failures are contained per server by the
   * manager, so a broken server degrades its own tools rather than throwing here.
   */
  public async initMcp(): Promise<void> {
    if (this.mcpConfigPath) {
      await this.mcpManager.loadConfigFile(this.mcpConfigPath, { connect: true });
    }
    await this.mcpManager.connectAll();
    await this.refreshTools();
  }

  /**
   * The current effective tool map: the engine's static tools plus every MCP
   * tool that is connected right now.
   *
   * MCP tools are resolved on demand rather than frozen at construction so a
   * server connected after the runner was built still contributes tools. The
   * engine remains the sole executor; these definitions call back into the
   * manager.
   */
  public async getTools(): Promise<Record<string, ToolDefinition>> {
    const mcpTools = await this.mcpManager.asCoreTools();
    return { ...this.engine.tools, ...mcpTools };
  }

  /**
   * Merge every currently-available MCP tool into the engine's tool map.
   *
   * Existing (core) tools are never shadowed: MCP tools are prefixed
   * (`mcp__<server>__<tool>`) and only fill keys the core map does not already
   * own. Engine construction fixes the map, so this is how a later connection
   * becomes visible to the loop.
   */
  public async refreshTools(): Promise<void> {
    const mcpTools = await this.mcpManager.asCoreTools();
    for (const [name, definition] of Object.entries(mcpTools)) {
      if (!this.engine.tools[name]) {
        this.engine.tools[name] = definition;
      }
    }
  }

  /**
   * How full the main model's context window is.
   *
   * The provider's `promptTokens` is preferred over any local estimate: it is
   * the count the provider itself billed, so it already covers the system prompt
   * and the tool schemas the branch does not contain. Only when no step has run
   * yet — a freshly loaded session, or a draft — does this fall back to a
   * character-based estimate of the branch, which is what keeps the meter from
   * reading zero for a conversation that is plainly not empty.
   *
   * `latestUsage` describes the session the engine is currently bound to, and
   * every path that rebinds or truncates that session discards it (`bindSession`).
   * There is deliberately NO session-identity guard here comparing
   * `engine.session` with `this.session`: that invariant is precisely what
   * `bindSession` maintains, so the comparison could never be false, and it would
   * not catch the case it appears to cover — `/clear` truncates the branch while
   * the session object (and therefore its identity) is unchanged, which is why
   * `reset()` has to drop the measurement itself rather than rely on a mismatch.
   */
  public getContextUsage(): ContextUsage {
    const mainModel = this.models.resolveBase('main').model;
    const limit = this.contextLimitFor?.(mainModel) ?? modelMetadataFor(mainModel).contextLimit;
    const reported = this.engine.latestUsage?.promptTokens;
    // A provider that does not report usage answers `NaN` rather than
    // `undefined`; `NaN` survives arithmetic and JSON-serializes to `null`, so it
    // is discarded here rather than rendered as an empty reading.
    const measured = typeof reported === 'number' && Number.isFinite(reported) ? reported : undefined;
    const tokens = measured ?? estimateContextTokens(this.getMessages());
    // A provider may report more than the table's window (a model the table does
    // not know, or a window extended after this release). Clamping keeps the
    // percentage inside the 0-100 range a progress bar assumes.
    const percent = limit > 0 ? Math.min(100, Math.round((tokens / limit) * 100)) : 0;
    return { tokens, limit, percent };
  }

  /**
   * Skills discoverable for this workspace (`.agents/skills/<name>/SKILL.md`),
   * with user-global skills merged in and shadowed by same-name workspace skills.
   */
  public async getSkills(): Promise<AgentSkill[]> {
    return discoverSkills(this.config.workspaceDir ?? process.cwd());
  }

  public listSessions(): SessionDescriptor[] {
    return listSessions(this.config.workspaceDir ?? process.cwd(), this.config.workspaceDir);
  }

  /** Build a caller for a route, falling back to the injected test caller. */
  private buildCaller(route: ModelRoute): StepModelCaller {
    if (this.callerFactory) {
      return this.callerFactory(route);
    }
    if (this.stepCaller) {
      return this.stepCaller;
    }
    throw new Error('AgentRunner has no step caller configured for route ' + route.model);
  }

  /**
   * Resolve a route and the fallback defaults to a pi-ai model and its key.
   * Supports OpenAI-compatible, Anthropic Claude, and Google Generative AI formats.
   */
  public static createModel(
    route: ModelRoute,
    defaults: { apiKey: string; baseURL?: string; provider?: string }
  ): PiTarget {
    const providerType = resolveProviderType(route, defaults.provider);
    let apiKey = route.apiKey ?? defaults.apiKey;
    let baseURL = route.baseURL ?? defaults.baseURL;

    if (providerType === 'anthropic') {
      apiKey = route.apiKey ?? process.env.ANTHROPIC_API_KEY ?? defaults.apiKey;
      baseURL =
        route.baseURL ??
        process.env.ANTHROPIC_BASE_URL ??
        (defaults.provider === 'anthropic' ? defaults.baseURL : undefined);
    } else if (providerType === 'google') {
      apiKey =
        route.apiKey ??
        process.env.GEMINI_API_KEY ??
        process.env.GOOGLE_GENERATIVE_AI_API_KEY ??
        defaults.apiKey;
      baseURL =
        route.baseURL ??
        process.env.GOOGLE_BASE_URL ??
        (defaults.provider === 'google' || defaults.provider === 'gemini'
          ? defaults.baseURL
          : undefined);
    }

    // Ignore OpenAI's default endpoint if it leaked into an Anthropic or Google route
    if (
      (providerType === 'anthropic' || providerType === 'google') &&
      baseURL?.includes('api.openai.com')
    ) {
      baseURL = undefined;
    }

    return {
      model: createPiModel({
        providerType,
        model: route.model,
        baseURL,
        reasoningEffort: route.reasoningEffort
      }),
      apiKey
    };
  }

  /**
   * Turn the AutoReview gate on or off at runtime without rebuilding the runner.
   * Takes effect on the next tool call.
   */
  public setAutoReview(enabled: boolean, mode?: AutoReviewMode, autoApprove?: boolean): void {
    this.config.autoReview = enabled;
    if (mode !== undefined) {
      this.config.autoReviewMode = mode;
    }
    if (autoApprove !== undefined) {
      this.config.autoApprove = autoApprove;
    }
    const currentMode = mode ?? this.config.autoReviewMode ?? 'lenient';
    const currentAutoApprove = autoApprove ?? this.config.autoApprove ?? (process.env.SUPERIU_AUTO_APPROVE !== '0');

    if (enabled) {
      const reviewCaller = this.callerFactory ? this.buildCaller(this.models.resolve('review')) : undefined;
      const rebuilt = new AutoReviewer({
        modelCaller: reviewCaller,
        rulesOnly: reviewCaller === undefined,
        mode: currentMode,
        autoApprove: currentAutoApprove,
        workspaceDir: this.config.workspaceDir ?? process.cwd()
      });
      this.reviewer = rebuilt;
      this.engine.reviewer = rebuilt;
    } else {
      this.reviewer = undefined;
      this.engine.reviewer = undefined;
    }
  }

  /**
   * Change the model for a role at runtime.
   *
   * `main` is what the chat UI's model selector drives. The new caller is built
   * eagerly but the running turn keeps the caller it started with, so switching
   * models mid-turn takes effect on the NEXT turn rather than corrupting the
   * turn already in flight.
   */
  public setModel(role: ModelRole, route: Partial<ModelRoute>): void {
    this.models.setRoute(role, route);
    if (role === 'main') {
      const resolved = this.models.resolve('main');
      this.session.updateModel(resolved.model, resolved.reasoningEffort);
    }

    if (role === 'main') {
      this.stepCaller = this.buildCaller(this.models.resolve('main'));
      this.engine.stepCaller = this.stepCaller;
    } else if (role === 'review' && this.callerFactory && this.config.autoReview !== false) {
      // Rebuild rather than patch `modelCaller`: `rulesOnly` is readonly and was
      // decided at construction, so a runner that started rule-only would ignore
      // an assigned caller. Requires `callerFactory` — with only an injected
      // caller there is no distinct model to build, and reusing the main caller
      // would let the main model approve its own actions, so the reviewer stays
      // rule-only instead.
      const mode = this.reviewer?.mode ?? this.config.autoReviewMode ?? 'lenient';
      const rebuilt = new AutoReviewer({
        modelCaller: this.buildCaller(this.models.resolve('review')),
        mode,
        autoApprove: this.config.autoApprove ?? (process.env.SUPERIU_AUTO_APPROVE !== '0'),
        workspaceDir: this.config.workspaceDir ?? process.cwd()
      });
      this.reviewer = rebuilt;
      this.engine.reviewer = rebuilt;
    } else if (role === 'memory') {
      // The synthesizer holds its caller privately, so swapping the memory model
      // means rebuilding it rather than mutating it from the outside.
      this.synthesizer = new MemorySynthesizer({
        modelCaller: this.buildCaller(this.models.resolve('memory'))
      });
    }
  }

  /** Every role's effective route, including the effort-scaled token budget. */
  public getModelRoutes(): Record<ModelRole, ModelRoute> {
    return this.models.listRoutes();
  }

  /**
   * Point the assembler and the loop engine at `session` and forget the
   * measurement that belonged to the previous one.
   *
   * `latestUsage` is the provider's own `promptTokens` for the last step the
   * engine ran, and the engine instance outlives any single session — the web
   * console and the CLI both switch sessions and `/clear` in place. Rebinding
   * without discarding it leaves `getContextUsage()` preferring a count that
   * belongs to a different conversation (or to the pre-`/clear` branch), which
   * is the meter's headline reading showing a number from the wrong session.
   *
   * The three fields move together or the meter goes wrong, so this is one
   * method rather than three copies of the same two assignments plus a reset.
   */
  private bindSession(session: SessionManager): void {
    // A metadata job in flight was scheduled against the session being left
    // behind, so bumping the sequence retires it: its replies fail the write
    // guard in `scheduleSessionMetadata` instead of landing on this session.
    this.metadataSeq++;
    this.session = session;
    this.assembler.session = session;
    this.engine.session = session;
    this.engine.latestUsage = undefined;
    this.reviewer?.clearSessionRules?.();
  }

  /** Switch to another session by file path, file name, session id, or id prefix. */
  public loadSession(reference: string): SessionManager {
    const workspaceDir = this.config.workspaceDir ?? process.cwd();
    let session: SessionManager;
    if (reference === 'main') {
      session = SessionManager.openMain(workspaceDir);
    } else {
      const resolved = resolveSessionFile(reference, workspaceDir, workspaceDir);
      if (!resolved) throw new Error(`Session '${reference}' not found`);
      session = SessionManager.open(resolved);
    }

    this.session.close();
    this.bindSession(session);
    if (this.session.header.model) {
      this.setModel('main', {
        model: this.session.header.model,
        reasoningEffort: parseReasoningEffort(this.session.header.reasoningEffort)
      });
    }
    return this.session;
  }

  public createSession(title?: string): SessionManager {
    const workspaceDir = this.config.workspaceDir ?? process.cwd();
    const currentRoute = this.models.resolve('main');
    this.session.close();
    this.bindSession(
      SessionManager.create({
        workspaceDir,
        cwd: workspaceDir,
        title,
        model: currentRoute.model,
        reasoningEffort: currentRoute.reasoningEffort
      })
    );
    return this.session;
  }

  /**
   * Delete a session by file path, file name, session id, or id prefix.
   * If the session is currently active, it is closed, removed from disk, and a fresh
   * unstarted draft session is created.
   */
  public deleteSession(reference: string): { deletedId: string; activeDeleted: boolean } {
    const workspaceDir = this.config.workspaceDir ?? process.cwd();
    const resolved = resolveSessionFile(reference, workspaceDir, workspaceDir);
    const activeSessionId = this.session.getSessionId();
    const activeFilePath = this.session.getFilePath();

    const isActive =
      activeSessionId === reference ||
      (resolved !== null && activeFilePath !== null && path.resolve(activeFilePath) === path.resolve(resolved));

    if ((resolved && path.basename(resolved) === 'main.jsonl') || (isActive && this.session.header.kind === 'main')) {
      throw new Error('The main session cannot be deleted');
    }

    if (!resolved) {
      if (isActive) {
        this.session.close();
        this.createSession();
        return { deletedId: activeSessionId, activeDeleted: true };
      }
      throw new Error(`Session '${reference}' not found`);
    }

    let deletedId = reference;
    try {
      const firstLine = fs.readFileSync(resolved, 'utf-8').split('\n', 1)[0];
      if (firstLine) {
        const header = JSON.parse(firstLine);
        if (header?.id) deletedId = header.id;
      }
    } catch {
      // Keep reference as deletedId fallback
    }

    if (isActive) {
      this.session.close();
    }

    try {
      if (fs.existsSync(resolved)) {
        fs.unlinkSync(resolved);
      }
    } catch (err) {
      throw new Error(`Failed to delete session file: ${err instanceof Error ? err.message : String(err)}`);
    }

    if (isActive) {
      this.createSession();
      return { deletedId, activeDeleted: true };
    }

    return { deletedId, activeDeleted: false };
  }

  public getMessages(limit?: number): ContextMessage[] {
    return this.session.getMessages(limit);
  }

  public getHistory(query?: string, limit?: number): PromptHistoryEntry[] {
    return this.history.search(this.config.workspaceDir ?? process.cwd(), query, limit);
  }

  /**
   * Mine the active branch for durable knowledge and persist it to `MEMORY.md`
   * (project facts) and `USER.md` (user preferences). `SOUL.md` is never touched.
   *
   * Callable at any time — typically on session close or from a shell command.
   * Facts already present in either file are skipped, so repeated calls over the
   * same conversation are idempotent.
   *
   * `modelCaller` overrides the runner's auxiliary caller for this one call;
   * without any caller (or when it fails) extraction falls back to the
   * deterministic keyword pass.
   */
  public async extractMemory(
    options: { modelCaller?: StepModelCaller; messages?: ContextMessage[] } = {}
  ): Promise<MemoryUpdateResult> {
    return this.synthesizer.extractAndApplyUpdates({
      messages: options.messages ?? this.getMessages(),
      memoryDir: this.config.memoryDir,
      modelCaller: options.modelCaller
    });
  }

  public abort(): void {
    if (this.currentAbortController) {
      this.currentAbortController.abort();
      this.currentAbortController = null;
    }
    this.status = 'idle';
  }

  /**
   * Settles when the background title/summary job finishes; already resolved
   * when none is running.
   *
   * Generation is deliberately NOT awaited by `run()`: the shell's `done` frame
   * and the user's next keystroke must not be gated on an auxiliary model call,
   * so the job is fired and forgotten. This exists only for hosts that own a
   * session file and want to read the title/summary after the write landed, and
   * for tests that need deterministic observation instead of a sleep.
   */
  public pendingSessionMetadata(): Promise<void> {
    return this.metadataInFlight ?? Promise.resolve();
  }

  /**
   * Refresh the session's title (once) and rolling summary (every completed
   * turn) in the background, against the `title` route.
   *
   * The caller is resolved HERE rather than at construction so the job always
   * runs on the route the user has currently selected, and it comes from
   * `builtinCallerFactory` rather than `buildCaller`: `buildCaller` falls back to
   * an injected `stepCaller`, which would consume the main loop's scripted steps
   * and make a fixture observe auxiliary traffic where it expected the turn's
   * own. When a seam was injected and no `metadataCaller` was given there is no
   * built-in caller, so the job stays inert.
   *
   * Nothing is awaited: the job is a side channel whose replies are written only
   * if the session is still the one that scheduled it.
   */
  private scheduleSessionMetadata(): void {
    const caller = this.metadataCaller ?? this.builtinCallerFactory?.(this.models.resolve('title'));
    if (!caller) return;

    // Both are write guards for everything below. `session` pins the identity the
    // snapshot belongs to, and `seq` is bumped by every bind/reset, so a reply
    // that arrives after the user switched sessions or ran `/clear` is dropped
    // instead of stamping one conversation's title and summary onto another (or
    // onto a branch the summary no longer describes).
    const session = this.session;
    const seq = ++this.metadataSeq;

    // Snapshotted synchronously, before the first await: the branch, title and
    // summary the job reasons about are exactly the ones the completed turn left
    // behind, not whatever a later turn appends while the caller is in flight.
    const messages = session.buildSessionContext();
    const currentTitle = sessionTitle(session.header);
    const previousSummary = sessionSummary(session.header);
    // The deterministic fallback for a title call that fails or answers nothing.
    // A blank first message is skipped: it would derive no title anyway and would
    // hide the first message that actually carries the request.
    const firstUserText = messages.find(
      (message) => message.role === 'user' && message.content?.trim()
    )?.content;
    const generator = new SessionMetadataGenerator({ modelCaller: caller });

    const job = (async () => {
      // `titleSource === 'user'` means a human named this session; an auto title
      // must never overwrite that, and a title-less header only ever carries
      // `'auto'`.
      if (currentTitle === undefined && session.header.titleSource !== 'user') {
        const generated = await generator.generateTitle(messages);
        // Both halves of the guard re-checked after the await: `session` pins the
        // identity the snapshot belongs to and `seq` proves no bind/reset happened
        // meanwhile, so a reply that arrives after the user switched sessions or
        // ran `/clear` is dropped instead of stamping one conversation's title and
        // summary onto another (or onto a branch the summary no longer describes).
        if (this.session !== session || this.metadataSeq !== seq) return;
        // A model reply is not required: the user's first message is always
        // available, so a failed or empty title call still gets a usable title.
        const title = generated ?? deriveTitleFromPrompt(firstUserText ?? '');
        if (title !== undefined) {
          // `'auto'` must be explicit: the parameter defaults to `'user'`, and a
          // user-sourced title would make every later turn refuse to regenerate
          // after a failure, pinning the header to whatever the first attempt
          // produced.
          session.updateTitle(title, 'auto');
        }
      }

      // Runs on EVERY completed turn — an existing title (or one a human set)
      // only skips the section above, never the refresh: the summary tracks the
      // conversation, which keeps growing after the title has settled.
      const summary = await generator.generateSummary(messages, previousSummary);
      // Absent means the call failed or returned nothing. A transient error must
      // never blank a stored summary, so the previous one stays as it is.
      if (summary === undefined) return;
      if (this.session !== session || this.metadataSeq !== seq) return;
      session.updateSummary(summary);
    })()
      // Swallowed by design: this is a background side channel, and an unhandled
      // rejection here would crash the host over a cosmetic failure.
      .catch(() => {})
      .finally(() => {
        // Only if the field still points here: a newer job has already replaced
        // it, and clearing a sibling's promise would make `pendingSessionMetadata`
        // resolve while work is still in flight.
        if (this.metadataInFlight === job) this.metadataInFlight = null;
      });

    this.metadataInFlight = job;
  }

  /** `/clear`: append a `reset_boundary` so the active branch restarts empty. */
  public reset(): void {
    this.abort();
    this.session.clear();
    // The branch is empty again, so a summary that describes what was just
    // discarded is a lie about the session the row now shows — dropped through
    // the same API an auto-write uses. The TITLE is kept deliberately: `/clear`
    // empties the branch, not the session, whose identity (and file) survives, so
    // re-deriving a title would rename a conversation the user still has open.
    this.session.updateSummary(undefined);
    // `/clear` truncates the branch in place, so the session object — and
    // therefore its identity — is unchanged, but the provider count describes
    // the messages that were just dropped. Rebinding here is what discards it;
    // a session-identity check in `getContextUsage()` could not see this case.
    // The same rebind retires an in-flight metadata job, because `bindSession`
    // bumps the sequence: a reply scheduled against the pre-`/clear` branch must
    // not land back as that branch's summary, so no separate bump is needed here.
    this.bindSession(this.session);
    this.emotion = createInitialEmotion();
    this.status = 'idle';
  }

  public close(): void {
    this.abort();
    this.jobs.close();
    this.languageServers.close();
    this.session.close();
    this.history.close();
  }

  /**
   * Run one turn.
   *
   * `options.model` / `options.modelRoute` pin this turn to a specific model
   * without changing the runner's configured routes, so a one-off override (for
   * example a chat message sent with a different model selected) does not leak
   * into the next turn.
   */
  public async run(
    prompt: string,
    callbacks?: RunnerCallbacks,
    options: {
      model?: string;
      modelRoute?: Partial<ModelRoute>;
      attachments?: MessageAttachment[];
      browser?: BrowserDriver;
    } = {}
  ): Promise<string> {
    if (this.status !== 'idle') {
      this.abort();
    }

    const workspaceDir = this.config.workspaceDir ?? process.cwd();

    this.setStatus('running', callbacks);
    this.currentAbortController = new AbortController();
    const signal = this.currentAbortController.signal;

    // Prompt recall is recorded before the turn so it survives an aborted run.
    this.history.append(prompt, workspaceDir, this.session.getSessionId());
    this.emotion = updateEmotionOnInteraction(this.emotion, { arousalDelta: 0.1 });

    try {
      this.setStatus('thinking', callbacks);

      const loopResult = await this.engine.run(prompt, {
        maxSteps: this.config.maxSteps,
        signal,
        model: options.model,
        modelRoute: options.modelRoute,
        attachments: options.attachments,
        browser: options.browser,
        callbacks: {
          onStepStart: (stepIndex) => {
            callbacks?.onStepStart?.(stepIndex);
            this.setStatus('thinking', callbacks);
          },
          onChunk: (chunk) => {
            this.setStatus('streaming', callbacks);
            callbacks?.onChunk?.(chunk);
          },
          onReasoning: (chunk) => {
            callbacks?.onReasoning?.(chunk);
          },
          onToolCall: (name, args) => {
            this.setStatus('tool_calling', callbacks);
            callbacks?.onToolCall?.(name, args);
          },
          onToolResult: (name, result, isError) => {
            this.emotion = updateEmotionOnInteraction(this.emotion, {
              valenceDelta: isError ? -0.2 : 0.05,
              fatigueDelta: 0.05
            });
            callbacks?.onToolResult?.(name, result, isError);
          },
          onError: (err) => {
            this.emotion = updateEmotionOnInteraction(this.emotion, { valenceDelta: -0.3 });
            callbacks?.onError?.(err);
          }
        }
      });

      this.emotion = decayEmotion(this.emotion);

      if (loopResult.aborted || signal.aborted) {
        this.setStatus('aborted', callbacks);
        this.setStatus('idle', callbacks);
        return loopResult.finalText || '[Task aborted by user]';
      }

      this.setStatus('completed', callbacks);
      this.setStatus('idle', callbacks);
      // Only the completed path. An aborted turn or an exception left a half-turn
      // behind, and a summary generated from it would describe work that never
      // finished, while the previous summary still describes the session truthfully;
      // the title is not lost either, because it is still absent and the next
      // completed turn regenerates it. Fired and not awaited: see
      // `pendingSessionMetadata` for why the turn must not wait on it.
      this.scheduleSessionMetadata();
      return loopResult.finalText;
    } catch (err: unknown) {
      const isAbort =
        signal.aborted ||
        (err instanceof Error && (err.name === 'AbortError' || err.message.includes('aborted')));

      if (isAbort) {
        this.setStatus('aborted', callbacks);
        this.setStatus('idle', callbacks);
        return '[Task aborted by user]';
      }

      this.setStatus('error', callbacks);
      this.setStatus('idle', callbacks);

      const errorObj = err instanceof Error ? err : new Error(String(err));
      callbacks?.onError?.(errorObj);
      throw errorObj;
    } finally {
      this.currentAbortController = null;
    }
  }
}
