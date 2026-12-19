/**
 * @file YardMark.test.tsx
 * @description The Yard mark: the glass container card from 48 px and the flat white card below, with five ribs as the moving part.
 */
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { YardMark } from './YardMark';

describe('YardMark', () => {
  it('draws the glass card from 48 px and the flat card below it', () => {
    const big = render(<YardMark size={64} />);
    const small = render(<YardMark size={38} />);
    expect(big.container.querySelector('filter')).not.toBeNull();
    expect(small.container.querySelector('filter')).toBeNull();
    expect(small.container.querySelectorAll('.m1')).toHaveLength(5);
  });
});
