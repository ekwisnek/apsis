// Shared guard for destructive fixture setup and integration tests.
const url = new URL(process.env.APSIS_TEST_DATABASE_URL || 'invalid:');
if (!['postgres:', 'postgresql:'].includes(url.protocol) || !/^\/[a-zA-Z0-9_]+_test$/.test(url.pathname)) {
  throw new Error('APSIS_TEST_DATABASE_URL must name a disposable PostgreSQL database ending in _test; DATABASE_URL is never used as a fallback');
}
module.exports = url;
