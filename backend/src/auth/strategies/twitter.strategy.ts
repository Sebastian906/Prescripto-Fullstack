import { Injectable } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { PassportStrategy } from '@nestjs/passport';
import { randomBytes } from 'node:crypto';
import {
  ProfileWithMetaData,
  Strategy,
} from '@superfaceai/passport-twitter-oauth2';
import { UsersService } from 'src/users/users.service';

const STATE_TTL_MS = 10 * 60 * 1000;
const MAX_PENDING = 10_000;

// store PKCE en memoria por proceso. Si escalas a varias instancias,
// reemplaza por express-session/Redis (StateStore de passport-oauth2).
const pkceStateStore = {
  pending: new Map<string, { verifier: string; expiresAt: number }>(),

  store(
    _req: unknown,
    verifier: string,
    _state: unknown,
    _meta: unknown,
    cb: (err: Error | null, handle?: string) => void,
  ) {
    if (this.pending.size >= MAX_PENDING) {
      this.pending.delete(this.pending.keys().next().value as string);
    }
    const handle = randomBytes(24).toString('hex');
    this.pending.set(handle, {
      verifier,
      expiresAt: Date.now() + STATE_TTL_MS,
    });
    cb(null, handle);
  },

  verify(
    _req: unknown,
    handle: string,
    _meta: unknown,
    cb: (
      err: Error | null,
      ok: string | boolean,
      info?: { message: string },
    ) => void,
  ) {
    const entry = handle ? this.pending.get(handle) : undefined;
    if (handle) this.pending.delete(handle);
    if (!entry || entry.expiresAt < Date.now()) {
      return cb(null, false, { message: 'Invalid or expired OAuth state' });
    }
    cb(null, entry.verifier);
  },
};

@Injectable()
export class TwitterStrategy extends PassportStrategy(Strategy, 'twitter') {
  constructor(
    configService: ConfigService,
    private readonly usersService: UsersService,
  ) {
    super({
      clientType: 'confidential',
      clientID: configService.get<string>('TWITTER_CLIENT_ID')!,
      clientSecret: configService.get<string>('TWITTER_CLIENT_SECRET')!,
      callbackURL: configService.get<string>('TWITTER_CALLBACK_URL')!,
      authorizationURL: 'https://x.com/i/oauth2/authorize',
      tokenURL: 'https://api.x.com/2/oauth2/token',
      userProfileURL:
        'https://api.x.com/2/users/me?user.fields=profile_image_url,confirmed_email',
      scope: ['tweet.read', 'users.read', 'users.email'],
      // superface fuerza pkce+state; este objeto evita exigir sesiones.
      store: pkceStateStore as any,
    });
  }

  async validate(
    _accessToken: string,
    _refreshToken: string,
    profile: ProfileWithMetaData,
    done: (err: unknown, user?: unknown) => void,
  ): Promise<void> {
    const raw = (profile._json ?? {}) as {
      confirmed_email?: string;
      profile_image_url?: string;
    };

    const result = await this.usersService.loginOAuth({
      name: profile.displayName || profile.username || '',
      email: raw.confirmed_email ?? '',
      image: raw.profile_image_url ?? profile.photos?.[0]?.value,
      provider: 'twitter',
    });

    done(null, result);
  }
}
