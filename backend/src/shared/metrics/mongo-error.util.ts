export function isMongoError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false;
  const name = (err as { name?: string }).name ?? '';
  return name.startsWith('Mongo') || name === 'MongooseError';
}
