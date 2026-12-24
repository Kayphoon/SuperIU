/**
 * Bridge from a resolved SuperIU route to a pi-ai model.
 *
 * pi-ai ships a catalog, but SuperIU routes name arbitrary models behind
 * arbitrary gateways, so a model is always built from the route. The catalog
 * only contributes facts about the model itself (which effort levels it takes,
 * whether it needs adaptive thinking, its output ceiling). Endpoint features it
 * lists, such as beta headers, are left out: a relay serving the same model id
 * may reject them.
 *
 * @module model/pi
 */
import type { Api, Model } from '@earendil-works/pi-ai';
import { ANTHROPIC_MODELS } from '@earendil-works/pi-ai/providers/anthropic.models';
import { DEEPSEEK_MODELS } from '@earendil-works/pi-ai/providers/deepseek.models';
import { GOOGLE_MODELS } from '@earendil-works/pi-ai/providers/google.models';
import { OPENAI_MODELS } from '@earendil-works/pi-ai/providers/openai.models';
import type { ProviderType, ReasoningEffort } from './router.js';

/** Everything a step needs to reach a model. */
export interface PiTarget {
  model: Model<Api>;
  apiKey: string;
}

export interface PiModelOptions {
  providerType: ProviderType;
  model: string;
  baseURL?: string;
  reasoningEffort?: ReasoningEffort;
}

type Catalog = Record<string, Model<Api> | undefined>;

const CATALOGS: Record<ProviderType, Catalog> = {
  anthropic: ANTHROPIC_MODELS as Catalog,
  google: GOOGLE_MODELS as Catalog,
  responses: OPENAI_MODELS as Catalog,
  openai: { ...(DEEPSEEK_MODELS as Catalog), ...(OPENAI_MODELS as Catalog) }
};

const APIS: Record<ProviderType, Api> = {
  anthropic: 'anthropic-messages',
  google: 'google-generative-ai',
  responses: 'openai-responses',
  openai: 'openai-completions'
};

const DEFAULT_BASE_URLS: Record<ProviderType, string> = {
  anthropic: 'https://api.anthropic.com',
  google: 'https://generativelanguage.googleapis.com/v1beta',
  responses: 'https://api.openai.com/v1',
  openai: 'https://api.openai.com/v1'
};

/** Output ceiling assumed for a model the catalog does not know. */
const UNKNOWN_MODEL_MAX_TOKENS = 128_000;

/** OpenAI's own reasoning families, which reject `max_tokens`. */
const OPENAI_REASONING_MODEL = /^(o\d|gpt-[5-9])/;

function resolveBaseUrl(providerType: ProviderType, baseURL?: string): string {
  const url = (baseURL || DEFAULT_BASE_URLS[providerType]).replace(/\/+$/, '');
  // Anthropic's SDK appends `/v1/messages`, while SuperIU settings store the
  // versioned root (`https://api.anthropic.com/v1`).
  return providerType === 'anthropic' ? url.replace(/\/v1$/, '') : url;
}

/**
 * pi-ai replays thinking only to the provider, API and model that produced it,
 * so OpenAI-format gateways are told apart by host.
 */
function providerName(providerType: ProviderType, baseUrl: string): string {
  if (providerType === 'anthropic' || providerType === 'google') return providerType;
  let host = baseUrl;
  try {
    host = new URL(baseUrl).host;
  } catch {
    // An unparseable URL fails on the request itself, with the provider's error.
  }
  if (host === 'api.openai.com') return 'openai';
  if (host === 'openrouter.ai') return 'openrouter';
  return host;
}

export function createPiModel(options: PiModelOptions): Model<Api> {
  const { providerType, model: id, reasoningEffort } = options;
  const baseUrl = resolveBaseUrl(providerType, options.baseURL);
  const provider = providerName(providerType, baseUrl);
  const official = baseUrl === DEFAULT_BASE_URLS[providerType];
  // A gateway may prefix the id it was asked for (`openai/gpt-5.5`).
  const bareId = id.trim().toLowerCase().split('/').pop() ?? '';
  const known = CATALOGS[providerType][bareId];

  let compat: Record<string, unknown> | undefined;
  if (providerType === 'anthropic') {
    compat = {
      forceAdaptiveThinking: (known?.compat as { forceAdaptiveThinking?: boolean } | undefined)
        ?.forceAdaptiveThinking,
      supportsEagerToolInputStreaming: official
    };
  } else if (providerType === 'google') {
    compat = known?.compat as Record<string, unknown> | undefined;
  } else if (providerType === 'openai') {
    compat = {
      supportsStore: official,
      maxTokensField:
        official || OPENAI_REASONING_MODEL.test(bareId) ? 'max_completion_tokens' : 'max_tokens'
    };
  }

  return {
    id,
    name: known?.name ?? id,
    api: APIS[providerType],
    provider,
    baseUrl,
    // The router already decided whether this model takes an effort. Without one
    // the request says nothing about reasoning and the provider's default holds.
    reasoning: reasoningEffort !== undefined,
    thinkingLevelMap: {
      off: 'none',
      // An unknown model gets the effort exactly as configured, except on
      // Gemini, whose thinking controls stop at `high`.
      ...(known
        ? known.thinkingLevelMap
        : providerType === 'google'
          ? {}
          : { xhigh: 'xhigh', max: 'max' })
    },
    input: known?.input ?? ['text', 'image'],
    cost: known?.cost ?? { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
    // 0 = unknown, which keeps pi-ai from trimming the output budget on a guess.
    contextWindow: known?.contextWindow ?? 0,
    maxTokens: known?.maxTokens ?? UNKNOWN_MODEL_MAX_TOKENS,
    ...(compat ? { compat } : {})
  } as Model<Api>;
}
