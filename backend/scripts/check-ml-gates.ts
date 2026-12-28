import 'dotenv/config';
import mongoose, { mongo } from 'mongoose';
import { mongoUri, parseArgs } from '../src/ml-serving/cli';
import { computeReadiness } from '../src/ml/readiness';

async function main(): Promise<void> {
  const args = parseArgs();
  await mongoose.connect(mongoUri(args.get('--db')));
  const db = mongoose.connection.db as mongo.Db;
  const { database, blocked, gates } = await computeReadiness(db);

  if (args.has('--json')) {
    console.log(JSON.stringify({ database, blocked, gates }, null, 2));
  } else {
    console.log(`Base de datos: ${database}\n`);
    console.log('| Gate | Criterio | Estado | Evidencia |');
    console.log('| --- | --- | --- | --- |');
    for (const gate of gates) {
      console.log(
        `| ${gate.id} | ${gate.criterion} | ${gate.status} | ${gate.evidence} |`,
      );
    }
    console.log(
      blocked
        ? '\nVEREDICTO: BLOQUEADO. El issue permanece deferred.'
        : '\nVEREDICTO: gates superados. Siguiente: pnpm ml:dataset.',
    );
  }

  await mongoose.disconnect();
  process.exit(blocked ? 2 : 0);
}

main().catch(async (error) => {
  console.error(error);
  await mongoose.disconnect().catch(() => undefined);
  process.exit(1);
});
