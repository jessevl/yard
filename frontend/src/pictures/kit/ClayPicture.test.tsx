/**
 * @file ClayPicture.test.tsx
 * @description The clay wrapper renders a canvas that assistive technology skips (never live). The sized box around it is Frameer's PictureBox, tested there.
 * Used by: the test run.
 */
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ClayPicture } from './ClayPicture';

describe('ClayPicture', () => {
  it('renders a canvas that assistive technology skips', () => {
    const { container } = render(<ClayPicture draw={() => false} version={1} />);
    const canvas = container.querySelector('canvas');
    expect(canvas).not.toBeNull();
    expect(canvas).toHaveAttribute('aria-hidden', 'true');
  });
});
