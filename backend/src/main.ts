import { NestFactory } from '@nestjs/core';
import { ValidationPipe } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { AppModule } from './app.module';
import { DocumentBuilder, SwaggerModule } from '@nestjs/swagger';
import { ThrottlerExceptionFilter } from './shared/throttler/throttler-exception.filter';
import { getJwtParityError } from './shared/utils/jwt-secrets.util';
import { buildCorsOptions } from './shared/utils/cors.util';

async function bootstrap() {
  const app = await NestFactory.create(AppModule, { rawBody: true });
  const jwtParityError = getJwtParityError(app.get(ConfigService));
  if (jwtParityError) {
    throw new Error(jwtParityError);
  }
  app.useGlobalPipes(
    new ValidationPipe({
      whitelist: true,
      forbidNonWhitelisted: true,
      transform: true,
      transformOptions: { enableImplicitConversion: true },
    }),
  );
  app.useGlobalFilters(new ThrottlerExceptionFilter());
  // rawBody + pipes untouched.
  app.enableCors(buildCorsOptions());

  // Swagger config
  const config = new DocumentBuilder()
    .setTitle('Prescripto API')
    .setDescription('API documentation for Prescripto application')
    .setVersion('1.0')
    .addBearerAuth()
    .build();

  const document = SwaggerModule.createDocument(app, config);
  SwaggerModule.setup('api/docs', app, document);

  const port = process.env.PORT || 3000;
  app.enableShutdownHooks();
  await app.listen(port, () => console.log(`Server started on port ${port}`));
}
bootstrap();
