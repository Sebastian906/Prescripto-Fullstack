import { Module } from '@nestjs/common';
import { ConfigModule, ConfigService } from '@nestjs/config';
import { MongooseModule } from '@nestjs/mongoose';
import { MetricsService } from '../metrics/metrics.service';

export function resolveMongoUri(raw: string): string {
  const [base, ...queryParts] = raw.split('?');
  const schemeEnd = base.indexOf('://') + 3;
  const pathStart = base.indexOf('/', schemeEnd);
  const hasDatabase =
    pathStart !== -1 && base.slice(pathStart + 1).replace(/\/+$/, '') !== '';
  const normalizedBase = base.replace(/\/+$/, '');
  const withDatabase = hasDatabase
    ? normalizedBase
    : `${normalizedBase}/prescripto`;
  return queryParts.length
    ? `${withDatabase}?${queryParts.join('?')}`
    : withDatabase;
}

@Module({
  imports: [
    MongooseModule.forRootAsync({
      imports: [ConfigModule],
      useFactory: (configService: ConfigService, metrics: MetricsService) => ({
        uri: resolveMongoUri(configService.get<string>('MONGODB_URI') ?? ''),
        onConnectionCreate: (connection) => {
          connection.on('connected', () => console.log('Database Connected'));
          connection.on('error', () =>
            metrics.mongoErrors.inc({ source: 'connection' }),
          );
          return connection;
        },
      }),
      inject: [ConfigService, MetricsService],
    }),
  ],
  exports: [MongooseModule],
})
export class DatabaseModule {}
