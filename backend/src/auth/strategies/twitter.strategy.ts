import { Injectable } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { PassportStrategy } from '@nestjs/passport';
import {
  ProfileWithMetaData,
  Strategy,
} from '@superfaceai/passport-twitter-oauth2';
import { UsersService } from 'src/users/users.service';
import { OAuthStateService } from '../oauth-state.service';

@Injectable()
export class TwitterStrategy extends PassportStrategy(Strategy, 'twitter') {
  constructor(
    configService: ConfigService,
    private readonly usersService: UsersService,
    oauthStateService: OAuthStateService,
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
      // superface fuerza pkce+state; el store persiste el verifier en Mongo
      // y lo liga al navegador que inicio el login.
      store: oauthStateService.createStore('twitter') as any,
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
