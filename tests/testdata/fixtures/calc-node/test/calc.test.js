import test from 'node:test';
import assert from 'node:assert/strict';
import { sliceLastPage } from '../src/calc.js';

test('returns partial items', () => {
  assert.deepEqual(sliceLastPage([1, 2], 5), [1, 2]);
});
