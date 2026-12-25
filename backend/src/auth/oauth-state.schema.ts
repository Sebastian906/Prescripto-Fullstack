import { Prop, Schema, SchemaFactory } from '@nestjs/mongoose';
import { HydratedDocument } from 'mongoose';

export type OAuthStateDocument = HydratedDocument<OAuthState>;

@Schema({ collection: 'oauthstates' })
export class OAuthState {
  @Prop({ required: true, unique: true })
  state: string;

  @Prop({ required: true })
  provider: string;

  @Prop({ required: true })
  bindingHash: string;

  @Prop()
  verifier?: string;

  @Prop({ type: Date, required: true })
  expiresAt: Date;
}

export const OAuthStateSchema = SchemaFactory.createForClass(OAuthState);
OAuthStateSchema.index({ expiresAt: 1 }, { expireAfterSeconds: 0 });
