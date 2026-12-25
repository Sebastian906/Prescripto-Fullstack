import { Injectable } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { PassportStrategy } from '@nestjs/passport';
import { Strategy } from 'passport-microsoft';
import { UsersService } from 'src/users/users.service';
import { OAuthStateService } from '../oauth-state.service';

// passport-microsoft no publica tipos; declaramos lo que realmente usamos.
type MicrosoftProfile = {
  displayName?: string;
  name?: { givenName?: string; familyName?: string };
  emails?: { value?: string }[];
};

@Injectable()
export class MicrosoftStrategy extends PassportStrategy(Strategy, 'microsoft') {
  constructor(
    configService: ConfigService,
    private readonly usersService: UsersService,
    oauthStateService: OAuthStateService,
  ) {
    super({
      clientID: configService.get<string>('MICROSOFT_CLIENT_ID')!,
      clientSecret: configService.get<string>('MICROSOFT_CLIENT_SECRET')!,
      callbackURL: configService.get<string>('MICROSOFT_CALLBACK_URL')!,
      scope: ['user.read'],
      // Cuentas personales suelen no traer `mail` en Graph; agrega el UPN
      // (su email real) al array `emails`.
      addUPNAsEmail: true,
      // State de un solo uso ligado al navegador que inicio el login.
      store: oauthStateService.createStore('microsoft'),
    });
  }

  async validate(
    _accessToken: string,
    _refreshToken: string,
    profile: MicrosoftProfile,
    done: (err: unknown, user?: unknown) => void,
  ): Promise<void> {
    const name =
      profile.displayName?.trim() ||
      [profile.name?.givenName, profile.name?.familyName]
        .filter(Boolean)
        .join(' ')
        .trim();

    const result = await this.usersService.loginOAuth({
      name,
      email: profile.emails?.[0]?.value ?? '',
      provider: 'microsoft',
    });

    done(null, result);
  }
}
