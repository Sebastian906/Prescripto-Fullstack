import { EventEmitter } from 'node:events';
import { ConflictException, ServiceUnavailableException } from '@nestjs/common';

const mockSpawn = jest.fn();
jest.mock('node:child_process', () => ({
  spawn: (...args: unknown[]) => mockSpawn(...args),
}));

import { MlJobsService } from 'src/ml/ml-jobs.service';

const flush = () => new Promise<void>((resolve) => setImmediate(resolve));

function fakeChild() {
  const child = new EventEmitter() as EventEmitter & {
    stdout: EventEmitter;
    stderr: EventEmitter;
    kill: jest.Mock;
  };
  child.stdout = new EventEmitter();
  child.stderr = new EventEmitter();
  child.kill = jest.fn();
  return child;
}

describe('MlJobsService lifecycle', () => {
  const audit = { record: jest.fn() };
  const connection = { name: 'prescripto_test' };
  let service: MlJobsService;

  beforeEach(() => {
    jest.clearAllMocks();
    audit.record.mockResolvedValue({});
    service = new MlJobsService(audit as never, connection as never);
  });

  it('persiste el audit de inicio antes de lanzar el proceso', async () => {
    const child = fakeChild();
    mockSpawn.mockReturnValue(child);
    const job = await service.start('gates');
    expect(audit.record).toHaveBeenCalledWith(
      expect.objectContaining({
        action: 'ml.job.start',
        entityId: job.id,
      }),
    );
    expect(mockSpawn).toHaveBeenCalledTimes(1);
    expect(mockSpawn.mock.calls[0][1]).toEqual(
      expect.arrayContaining(['ml:gates', '--db', 'prescripto_test']),
    );

    child.emit('close', 0);
    await flush();
    expect(service.getJob(job.id).status).toBe('succeeded');
    expect(audit.record).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'ml.job.finish' }),
    );
  });

  it('no lanza el proceso si falla el audit de inicio', async () => {
    audit.record.mockRejectedValueOnce(new Error('db down'));
    await expect(service.start('gates')).rejects.toBeInstanceOf(
      ServiceUnavailableException,
    );
    expect(mockSpawn).not.toHaveBeenCalled();
    expect(service.listJobs()[0].status).toBe('failed');
  });

  it('retiene el slot hasta confirmar que el proceso cancelado cerro', async () => {
    const child = fakeChild();
    mockSpawn.mockReturnValue(child);
    const job = await service.start('gates');

    const cancelled = await service.cancel(job.id);
    expect(cancelled.status).toBe('running');
    expect(child.kill).toHaveBeenCalledWith('SIGTERM');
    expect(audit.record).toHaveBeenCalledWith(
      expect.objectContaining({
        action: 'ml.job.cancel',
        meta: expect.objectContaining({ reason: 'admin' }) as unknown,
      }),
    );
    await expect(service.start('gates')).rejects.toBeInstanceOf(
      ConflictException,
    );

    child.emit('close', null);
    await flush();
    expect(service.getJob(job.id).status).toBe('cancelled');
    expect(audit.record).toHaveBeenCalledWith(
      expect.objectContaining({
        action: 'ml.job.finish',
        meta: expect.objectContaining({ reason: 'admin' }) as unknown,
      }),
    );
  });
});
