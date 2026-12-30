import { Controller, Get } from '@nestjs/common';
import { AppService } from './app.service';
import { SkipThrottle } from '@nestjs/throttler';

@Controller()
export class AppController {
  constructor(private readonly appService: AppService) {}

  @Get()
  getHello(): string {
    return this.appService.getHello();
  }

  // Public + throttle-exempt: compose healthcheck and probes hit this every
  // few seconds. `/health` is the alias contract; `/api/health` is documented
  // and used by compose.yml / docs/DOCKER.md.
  @Get(['api/health', 'health'])
  @SkipThrottle()
  getHealth(): { status: string } {
    return { status: 'ok' };
  }
}
