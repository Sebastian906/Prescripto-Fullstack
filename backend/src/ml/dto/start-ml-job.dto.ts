import { ApiProperty } from '@nestjs/swagger';
import { IsIn } from 'class-validator';
import { ML_TASKS, type MlTaskId } from '../ml-jobs.service';

export class StartMlJobDto {
  @ApiProperty({ enum: ML_TASKS, description: 'Allowlisted ML task id' })
  @IsIn([...ML_TASKS])
  task!: MlTaskId;
}
