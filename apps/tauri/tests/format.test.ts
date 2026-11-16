import { expect, test } from 'vitest';
import { remoteName } from '../src/lib/format';
test('remote labels remove controls and direction overrides without splitting Unicode characters', () => {
  expect(remoteName('"Alice\u202e\u0001" <sip:a@pbx.test>')).toBe('Alice');
  expect(Array.from(remoteName(`sip:${'☎️'.repeat(100)}@pbx.test`)).length).toBe(64);
});
