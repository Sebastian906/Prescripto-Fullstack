import {
  Body,
  Controller,
  Delete,
  Get,
  NotFoundException,
  Param,
  Post,
  Res,
  UseGuards,
} from '@nestjs/common';
import { ApiHeader, ApiOperation, ApiTags } from '@nestjs/swagger';
import type { Response } from 'express';
import { AuthAdminGuard } from 'src/shared/guards/auth-admin.guard';
import { MlService } from './ml.service';
import { StartMlJobDto } from './dto/start-ml-job.dto';
import { MlJobsService } from './ml-jobs.service';

@ApiTags('ML')
@Controller('api/ml')
export class MlController {
  constructor(
    private readonly ml: MlService,
    private readonly jobs: MlJobsService,
  ) {}

  @Get('overview')
  @ApiOperation({
    summary:
      'Admin ML insights: live business readiness + offline experiment metrics',
  })
  @ApiHeader({
    name: 'atoken',
    description: 'Admin JWT authentication token',
    required: true,
  })
  @UseGuards(AuthAdminGuard)
  overview() {
    return this.ml.getOverview();
  }

  @Get('jobs')
  @ApiOperation({
    summary: 'Admin ML operator: allowlisted tasks + in-memory jobs',
  })
  @ApiHeader({
    name: 'atoken',
    description: 'Admin JWT authentication token',
    required: true,
  })
  @UseGuards(AuthAdminGuard)
  jobsList() {
    return { tasks: this.jobs.listTasks(), jobs: this.jobs.listJobs() };
  }

  @Post('jobs')
  @ApiOperation({ summary: 'Start an allowlisted offline ML task (admin)' })
  @ApiHeader({
    name: 'atoken',
    description: 'Admin JWT authentication token',
    required: true,
  })
  @UseGuards(AuthAdminGuard)
  startJob(@Body() dto: StartMlJobDto) {
    return this.jobs.start(dto.task);
  }

  @Get('jobs/:id')
  @ApiOperation({ summary: 'Poll an ML job (admin)' })
  @ApiHeader({
    name: 'atoken',
    description: 'Admin JWT authentication token',
    required: true,
  })
  @UseGuards(AuthAdminGuard)
  job(@Param('id') id: string) {
    return this.jobs.getJob(id);
  }

  @Delete('jobs/:id')
  @ApiOperation({ summary: 'Cancel a running ML job (admin)' })
  @ApiHeader({
    name: 'atoken',
    description: 'Admin JWT authentication token',
    required: true,
  })
  @UseGuards(AuthAdminGuard)
  cancelJob(@Param('id') id: string) {
    return this.jobs.cancel(id);
  }

  @Get('demand/series.csv')
  @ApiOperation({
    summary: 'Download summarized weekly demand series (admin CSV)',
  })
  @ApiHeader({
    name: 'atoken',
    description: 'Admin JWT authentication token',
    required: true,
  })
  @UseGuards(AuthAdminGuard)
  async demandSeriesCsv(@Res({ passthrough: true }) res: Response) {
    const csv = await this.ml.getDemandSeriesCsv();
    if (csv === null) {
      throw new NotFoundException('demand-seed.csv no disponible');
    }
    res.setHeader('Content-Type', 'text/csv; charset=utf-8');
    res.setHeader(
      'Content-Disposition',
      'attachment; filename="demand-weekly-summary.csv"',
    );
    res.send(csv);
  }
}
