import {
  blockingGates,
  parseGatesReport,
  segmentationVerdict,
  type GatesReport,
} from '../ml/segmentation/gate';

const passing: GatesReport = {
  blocked: false,
  gates: [
    { id: 'G1', criterion: 'volumen', status: 'PASA', evidence: 'reales=2500' },
    { id: 'G2', criterion: 'consent', status: 'PASA', evidence: 'ok' },
    { id: 'G3', criterion: 'label', status: 'PASA', evidence: 'ok' },
    { id: 'G4', criterion: 'phi', status: 'PASA', evidence: 'ok' },
    { id: 'G5', criterion: 'tooling', status: 'PASA', evidence: 'ok' },
    {
      id: 'G2s',
      criterion: 'informativo',
      status: 'NO PASA',
      evidence: 'x',
      required: false,
    },
  ],
};

describe('segmentation gate', () => {
  it('blocks when the driver is off (default)', () => {
    expect(segmentationVerdict(passing, undefined).run).toBe(false);
    expect(segmentationVerdict(passing, 'off').run).toBe(false);
  });

  it('runs only with driver on and every required gate PASA', () => {
    expect(segmentationVerdict(passing, 'on').run).toBe(true);
  });

  it('blocks when a required gate row is missing', () => {
    const report: GatesReport = {
      blocked: false,
      gates: [
        { id: 'G1', criterion: 'volumen', status: 'PASA', evidence: 'ok' },
        { id: 'G2', criterion: 'consent', status: 'PASA', evidence: 'ok' },
        { id: 'G3', criterion: 'label', status: 'PASA', evidence: 'ok' },
        { id: 'G4', criterion: 'phi', status: 'PASA', evidence: 'ok' },
      ],
    };
    expect(segmentationVerdict(report, 'on').run).toBe(false);
  });

  it('treats a required DESCONOCIDO as blocking', () => {
    const report: GatesReport = {
      blocked: false,
      gates: [
        {
          id: 'G5',
          criterion: 'tooling',
          status: 'DESCONOCIDO',
          evidence: 'pnpm',
        },
      ],
    };
    expect(blockingGates(report).map((gate) => gate.id)).toEqual(['G5']);
    expect(segmentationVerdict(report, 'on').run).toBe(false);
  });

  it('ignores informational gates', () => {
    expect(blockingGates(passing)).toEqual([]);
    expect(segmentationVerdict(passing, 'on').run).toBe(true);
  });

  it('rejects a malformed gates.json', () => {
    expect(() => parseGatesReport('{"gates":[]}')).toThrow();
    expect(() =>
      parseGatesReport('{"blocked":false,"gates":[{"id":"G1"}]}'),
    ).toThrow();
  });

  it('parses the ml:gates --json shape and blocks', () => {
    const report = parseGatesReport(
      JSON.stringify({
        blocked: true,
        gates: [
          {
            id: 'G1',
            criterion: 'v',
            status: 'NO PASA',
            evidence: 'reales=37',
          },
        ],
      }),
    );
    expect(report.blocked).toBe(true);
    expect(segmentationVerdict(report, 'on').run).toBe(false);
  });
});
