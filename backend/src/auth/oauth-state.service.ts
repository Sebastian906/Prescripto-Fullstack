import { Injectable } from '@nestjs/common';
import { InjectModel } from '@nestjs/mongoose';
import { Model } from 'mongoose';
import { createHash, randomBytes } from 'node:crypto';
import { OAuthState, OAuthStateDocument } from './oauth-state.schema';

const STATE_TTL_MS = 10 * 60 * 1000;
const COOKIE_PATH = '/api/auth';

type StateRequest = {
  headers?: { cookie?: string };
  res?: {
    cookie: (name: string, value: string, options: object) => void;
    clearCookie: (name: string, options: object) => void;
  };
};

type StoreCallback = (err: Error | null, handle?: string) => void;
type VerifyCallback = (
  err: Error | null,
  ok?: string | boolean,
  info?: { message: string },
) => void;

function readCookie(req: StateRequest, name: string): string | null {
  const header = req.headers?.cookie;
  if (!header) return null;
  for (const part of header.split(';')) {
    const sep = part.indexOf('=');
    if (sep === -1) continue;
    if (part.slice(0, sep).trim() !== name) continue;
    try {
      return decodeURIComponent(part.slice(sep + 1).trim());
    } catch {
      return null;
    }
  }
  return null;
}

@Injectable()
export class OAuthStateService {
  constructor(
    @InjectModel(OAuthState.name)
    private readonly stateModel: Model<OAuthStateDocument>,
  ) {}

  /**
   * Store compatible con passport-oauth2: el `state` enviado al proveedor
   * queda ligado a una cookie del navegador que inicio el login. La entrada
   * se persiste en MongoDB para sobrevivir a otra replica y se consume una
   * sola vez con `findOneAndDelete`.
   */
  createStore(provider: 'microsoft' | 'twitter') {
    const cookieName = `prescripto_oauth_state_${provider}`;

    return {
      store: async (
        req: StateRequest,
        verifier: string | undefined,
        _state: unknown,
        _meta: unknown,
        cb: StoreCallback,
      ): Promise<void> => {
        try {
          if (!req.res || typeof req.res.cookie !== 'function') {
            cb(new Error('OAuth state requires response cookie support'));
            return;
          }
          const handle = randomBytes(24).toString('hex');
          const binding = randomBytes(32).toString('hex');
          await this.stateModel.create({
            state: handle,
            provider,
            bindingHash: this.hashBinding(binding),
            ...(verifier ? { verifier } : {}),
            expiresAt: new Date(Date.now() + STATE_TTL_MS),
          });
          req.res.cookie(cookieName, binding, {
            httpOnly: true,
            sameSite: 'lax',
            secure: process.env.NODE_ENV === 'production',
            path: COOKIE_PATH,
            maxAge: STATE_TTL_MS,
          });
          cb(null, handle);
        } catch (err) {
          cb(
            err instanceof Error
              ? err
              : new Error('Failed to store OAuth state'),
          );
        }
      },

      verify: async (
        req: StateRequest,
        providedState: unknown,
        _meta: unknown,
        cb: VerifyCallback,
      ): Promise<void> => {
        const binding = readCookie(req, cookieName);
        if (typeof providedState !== 'string' || !providedState || !binding) {
          cb(null, false, { message: 'Unable to verify OAuth state.' });
          return;
        }
        try {
          const doc = await this.stateModel
            .findOneAndDelete({
              state: providedState,
              provider,
              bindingHash: this.hashBinding(binding),
              expiresAt: { $gt: new Date() },
            })
            .lean()
            .exec();
          if (!doc) {
            cb(null, false, { message: 'Invalid or expired OAuth state.' });
            return;
          }
          req.res?.clearCookie(cookieName, { path: COOKIE_PATH });
          cb(null, doc.verifier ?? true);
        } catch (err) {
          cb(
            err instanceof Error
              ? err
              : new Error('Failed to verify OAuth state'),
          );
        }
      },
    };
  }

  private hashBinding(binding: string): string {
    return createHash('sha256').update(binding).digest('hex');
  }
}
