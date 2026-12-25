import { createHash } from 'node:crypto';
import { OAuthStateService } from './oauth-state.service';

type StoredState = {
  state: string;
  provider: string;
  bindingHash: string;
  verifier?: string;
  expiresAt: Date;
};

describe('OAuthStateService', () => {
  let service: OAuthStateService;
  let stateModel: { create: jest.Mock; findOneAndDelete: jest.Mock };
  let query: { lean: jest.Mock; exec: jest.Mock };
  let res: { cookie: jest.Mock; clearCookie: jest.Mock };

  function runStore(
    store: ReturnType<OAuthStateService['createStore']>,
    req: unknown,
    verifier?: string,
  ): Promise<string | undefined> {
    return new Promise((resolve, reject) => {
      void store.store(req as never, verifier, undefined, {}, (err, handle) =>
        err ? reject(err) : resolve(handle),
      );
    });
  }

  function runVerify(
    store: ReturnType<OAuthStateService['createStore']>,
    req: unknown,
    state: unknown,
  ): Promise<{ ok?: string | boolean; info?: { message?: string } }> {
    return new Promise((resolve, reject) => {
      void store.verify(req as never, state, {}, (err, ok, info) =>
        err ? reject(err) : resolve({ ok, info }),
      );
    });
  }

  beforeEach(() => {
    stateModel = {
      create: jest.fn().mockResolvedValue({}),
      findOneAndDelete: jest.fn(),
    };
    query = { lean: jest.fn(), exec: jest.fn() };
    query.lean.mockReturnValue(query);
    query.exec.mockResolvedValue(null);
    stateModel.findOneAndDelete.mockReturnValue(query);
    service = new OAuthStateService(stateModel as never);
    res = { cookie: jest.fn(), clearCookie: jest.fn() };
  });

  it('persists a hashed browser binding and returns a single-use state handle', async () => {
    const store = service.createStore('twitter');
    expect(store.store).toHaveLength(5);
    expect(store.verify).toHaveLength(4);

    const handle = await runStore(store, { headers: {}, res }, 'pkce-verifier');
    const stored = stateModel.create.mock.calls[0][0] as StoredState;
    const binding = res.cookie.mock.calls[0][1] as string;

    expect(handle).toMatch(/^[0-9a-f]{48}$/);
    expect(stored).toMatchObject({
      state: handle,
      provider: 'twitter',
      verifier: 'pkce-verifier',
    });
    expect(stored.bindingHash).toBe(
      createHash('sha256').update(binding).digest('hex'),
    );
    expect(stored.bindingHash).not.toBe(binding);
    expect(stored.expiresAt.getTime()).toBeGreaterThan(Date.now());
    expect(res.cookie).toHaveBeenCalledWith(
      'prescripto_oauth_state_twitter',
      binding,
      expect.objectContaining({
        httpOnly: true,
        sameSite: 'lax',
        path: '/api/auth',
        maxAge: 10 * 60 * 1000,
      }),
    );
  });

  it('supports Microsoft without a PKCE verifier', async () => {
    const store = service.createStore('microsoft');

    await runStore(store, { headers: {}, res });
    const stored = stateModel.create.mock.calls[0][0] as StoredState;

    expect(stored.provider).toBe('microsoft');
    expect(stored).not.toHaveProperty('verifier');
    expect(res.cookie.mock.calls[0][0]).toBe(
      'prescripto_oauth_state_microsoft',
    );
  });

  it('rejects callbacks with missing state or missing browser cookie', async () => {
    const store = service.createStore('twitter');

    const noCookie = await runVerify(
      store,
      { headers: {}, res },
      'state-value',
    );
    const noState = await runVerify(
      store,
      { headers: { cookie: 'prescripto_oauth_state_twitter=abc' }, res },
      undefined,
    );

    expect(noCookie.ok).toBe(false);
    expect(noState.ok).toBe(false);
    expect(stateModel.findOneAndDelete).not.toHaveBeenCalled();
  });

  it('consumes matching state once and returns the stored PKCE verifier', async () => {
    const store = service.createStore('twitter');
    query.exec.mockResolvedValue({ verifier: 'pkce-verifier' });

    const result = await runVerify(
      store,
      {
        headers: {
          cookie: 'other=1; prescripto_oauth_state_twitter=browser-binding',
        },
        res,
      },
      'state-value',
    );

    expect(result.ok).toBe('pkce-verifier');
    expect(stateModel.findOneAndDelete).toHaveBeenCalledWith({
      state: 'state-value',
      provider: 'twitter',
      bindingHash: createHash('sha256').update('browser-binding').digest('hex'),
      expiresAt: { $gt: expect.any(Date) },
    });
    expect(res.clearCookie).toHaveBeenCalledWith(
      'prescripto_oauth_state_twitter',
      { path: '/api/auth' },
    );
  });

  it('returns true for a Microsoft state without PKCE verifier', async () => {
    const store = service.createStore('microsoft');
    query.exec.mockResolvedValue({});

    const result = await runVerify(
      store,
      { headers: { cookie: 'prescripto_oauth_state_microsoft=abc' }, res },
      'state-value',
    );

    expect(result.ok).toBe(true);
  });

  it('rejects unknown, expired, already used or mismatched state', async () => {
    const store = service.createStore('twitter');

    const result = await runVerify(
      store,
      { headers: { cookie: 'prescripto_oauth_state_twitter=wrong' }, res },
      'state-value',
    );

    expect(result.ok).toBe(false);
    expect(result.info?.message).toBe('Invalid or expired OAuth state.');
    expect(res.clearCookie).not.toHaveBeenCalled();
  });

  it('fails closed when cookie support or database storage is unavailable', async () => {
    const store = service.createStore('twitter');
    res.cookie.mockImplementation(() => {
      throw new Error('no cookie support');
    });

    await expect(runStore(store, { headers: {}, res })).rejects.toThrow(
      'no cookie support',
    );
    await expect(runStore(store, { headers: {} })).rejects.toThrow(
      'OAuth state requires response cookie support',
    );
  });
});
