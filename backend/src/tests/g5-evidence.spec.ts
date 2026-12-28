import { evaluateG5Attestation } from 'src/ml/g5-evidence';

const now = Date.parse('2026-12-28T12:00:00.000Z');

const attestation = (overrides: Record<string, unknown> = {}) =>
  JSON.stringify({
    generatedAt: '2026-12-28T11:00:00.000Z',
    commit: 'abcdef1234567890',
    checks: [
      { name: 'lint', passed: true },
      { name: 'prettier', passed: true },
      { name: 'jest', passed: true },
      { name: 'build', passed: true },
    ],
    ...overrides,
  });

describe('evaluateG5Attestation', () => {
  it('pasa solo con los cuatro checks verdes y vigentes', () => {
    const result = evaluateG5Attestation(attestation(), now);
    expect(result.status).toBe('PASA');
    expect(result.evidence).toContain('abcdef123456');
  });

  it('falla si un check fallo o falta', () => {
    expect(
      evaluateG5Attestation(
        attestation({
          checks: [
            { name: 'lint', passed: true },
            { name: 'prettier', passed: true },
            { name: 'jest', passed: false },
            { name: 'build', passed: true },
          ],
        }),
        now,
      ).status,
    ).toBe('NO PASA');
    expect(
      evaluateG5Attestation(
        attestation({ checks: [{ name: 'lint', passed: true }] }),
        now,
      ).status,
    ).toBe('NO PASA');
  });

  it('rechaza atestaciones vencidas o invalidas', () => {
    expect(
      evaluateG5Attestation(
        attestation({ generatedAt: '2026-12-01T00:00:00.000Z' }),
        now,
      ).status,
    ).toBe('NO PASA');
    expect(evaluateG5Attestation('no-json', now).status).toBe('NO PASA');
  });
});
