import { Module } from '@nestjs/common';
import { AuthAdminModule } from 'src/shared/guards/auth-admin.module';
import { AuditModule } from '../audit/audit.module';
import { MlController } from './ml.controller';
import { MlJobsService } from './ml-jobs.service';
import { MlService } from './ml.service';

@Module({
  imports: [AuthAdminModule, AuditModule],
  controllers: [MlController],
  providers: [MlService, MlJobsService],
})
export class MlModule {}
