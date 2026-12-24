import { describe, expect, it } from 'bun:test';
import { greet } from '../src/canary';

describe('frontend canary', () => {
    it('returns canary', () => {
        expect(greet()).toBe('canary');
    });
});
