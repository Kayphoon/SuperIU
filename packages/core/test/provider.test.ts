import { afterEach, describe, it, expect, vi } from 'vitest';
import {
  resolveProviderType,
  supportsReasoningEffort,
  type ModelRoute
} from '../src/model/router.js';
import { AgentRunner } from '../src/runner.js';

describe('Multi-provider routing and pi-ai integration', () => {
  describe('resolveProviderType', () => {
    it('resolves explicit anthropic provider', () => {
      const route: ModelRoute = { model: 'claude-3-5-sonnet-20241022', provider: 'anthropic' };
      expect(resolveProviderType(route)).toBe('anthropic');
    });

    it('resolves explicit google / gemini provider', () => {
      const route1: ModelRoute = { model: 'gemini-2.5-pro', provider: 'google' };
      expect(resolveProviderType(route1)).toBe('google');

      const route2: ModelRoute = { model: 'gemini-2.5-flash', provider: 'gemini' };
      expect(resolveProviderType(route2)).toBe('google');
    });

    it('routes gemini with /openai baseURL to openai compatible provider', () => {
      const route: ModelRoute = {
        model: 'gemini-2.5-flash',
        provider: 'gemini',
        baseURL: 'https://generativelanguage.googleapis.com/v1beta/openai/'
      };
      expect(resolveProviderType(route)).toBe('openai');
    });

    it('resolves standard openai-compatible providers to openai', () => {
      expect(resolveProviderType({ model: 'gpt-4o', provider: 'openai' })).toBe('openai');
      expect(resolveProviderType({ model: 'deepseek-flash', provider: 'deepseek' })).toBe('openai');
      expect(resolveProviderType({ model: 'llama3', provider: 'ollama' })).toBe('openai');
      expect(resolveProviderType({ model: 'meta-llama/llama-3', provider: 'openrouter' })).toBe('openai');
    });

    it('resolves responses / response provider to responses', () => {
      expect(resolveProviderType({ model: 'gpt-4o', provider: 'responses' })).toBe('responses');
      expect(resolveProviderType({ model: 'gpt-4o', provider: 'response' })).toBe('responses');
      expect(resolveProviderType({ model: 'gpt-4o', provider: 'openai-responses' })).toBe('responses');
      expect(resolveProviderType({ model: 'custom', baseURL: 'https://api.openai.com/v1/responses' })).toBe('responses');
    });

    it('auto-detects anthropic by baseURL', () => {
      const route: ModelRoute = {
        model: 'custom-model',
        baseURL: 'https://api.anthropic.com/v1'
      };
      expect(resolveProviderType(route)).toBe('anthropic');
    });

    it('auto-detects anthropic by model id without proxy', () => {
      const route: ModelRoute = {
        model: 'claude-3-7-sonnet-20250219'
      };
      expect(resolveProviderType(route)).toBe('anthropic');
    });

    it('auto-detects google by native generative language baseURL', () => {
      const route: ModelRoute = {
        model: 'custom-model',
        baseURL: 'https://generativelanguage.googleapis.com/v1beta'
      };
      expect(resolveProviderType(route)).toBe('google');
    });
  });

  describe('supportsReasoningEffort for OpenAI-format reasoning models', () => {
    it('does not send reasoning_effort to non-OpenAI-ladder models by default', () => {
      expect(supportsReasoningEffort('claude-3-7-sonnet-20250219')).toBe(false);
      expect(supportsReasoningEffort('gpt-4o')).toBe(false);
    });

    it('recognizes openai, deepseek and gemini reasoning models', () => {
      expect(supportsReasoningEffort('o3-mini')).toBe(true);
      expect(supportsReasoningEffort('gemini-2.5-pro')).toBe(true);
      expect(supportsReasoningEffort('deepseek-flash')).toBe(true);
    });
  });

  describe('AgentRunner.setAutoReview', () => {
    const makeRunner = (): AgentRunner =>
      new AgentRunner({
        workspaceDir: '/tmp',
        stepCaller: async () => ({ text: 'ok' })
      });

    it('clears the reviewer when auto-review is disabled', () => {
      const runner = makeRunner();
      expect(runner.reviewer).toBeDefined();

      runner.setAutoReview(false);

      expect(runner.reviewer).toBeUndefined();
    });

    it('rebuilds the reviewer when auto-review is re-enabled', () => {
      const runner = makeRunner();
      runner.setAutoReview(false);
      expect(runner.reviewer).toBeUndefined();

      runner.setAutoReview(true);

      expect(runner.reviewer).toBeDefined();
    });

    it('keeps the reviewer defined when the review model is changed', () => {
      const runner = makeRunner();
      runner.setAutoReview(true);
      expect(runner.reviewer).toBeDefined();

      runner.setModel('review', { model: 'gpt-4o-mini' });

      expect(runner.reviewer).toBeDefined();
    });
  });

  describe('AgentRunner.createModel', () => {
    afterEach(() => vi.unstubAllEnvs());

    const create = (route: ModelRoute, baseURL?: string) =>
      AgentRunner.createModel(route, { apiKey: 'default-key', baseURL });

    it('resolves each provider type to its API and official endpoint', () => {
      vi.stubEnv('ANTHROPIC_API_KEY', undefined);
      vi.stubEnv('ANTHROPIC_BASE_URL', undefined);
      vi.stubEnv('GEMINI_API_KEY', undefined);
      vi.stubEnv('GOOGLE_GENERATIVE_AI_API_KEY', undefined);
      vi.stubEnv('GOOGLE_BASE_URL', undefined);
      const cases = [
        ['anthropic', 'claude-sonnet-4-5', 'anthropic-messages', 'https://api.anthropic.com'],
        ['google', 'gemini-2.5-flash', 'google-generative-ai', 'https://generativelanguage.googleapis.com/v1beta'],
        ['openai', 'gpt-4o', 'openai-completions', 'https://api.openai.com/v1'],
        ['responses', 'gpt-4o', 'openai-responses', 'https://api.openai.com/v1']
      ];
      for (const [provider, id, api, baseUrl] of cases) {
        const target = create({ provider, model: id });
        expect(target.model).toMatchObject({ id, api, baseUrl });
        expect(target.apiKey).toBe('default-key');
      }
    });

    it('prefers the key and endpoint a route names', () => {
      const target = create(
        { provider: 'openai', model: 'm', apiKey: 'route-key', baseURL: 'https://relay.example/v1/' },
        'https://default.example/v1'
      );
      expect(target.apiKey).toBe('route-key');
      expect(target.model).toMatchObject({
        baseUrl: 'https://relay.example/v1',
        provider: 'relay.example'
      });
    });

    it('accepts an Anthropic endpoint with or without its /v1', () => {
      for (const baseURL of ['https://relay.example/v1', 'https://relay.example/v1/', 'https://relay.example']) {
        expect(create({ provider: 'anthropic', model: 'c', baseURL }).model.baseUrl).toBe(
          'https://relay.example'
        );
      }
    });
  });
});
