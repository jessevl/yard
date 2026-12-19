/**
 * @file KindTag.test.tsx
 * @description KindTag: the kind's colour class and its word.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { KindTag } from './KindTag';

describe('KindTag', () => {
  it('has the kind colour class and its word', () => {
    render(<KindTag kind="backups">Backups</KindTag>);
    expect(screen.getByText('Backups').closest('.sp-kind')).toHaveClass('sp-k-backups');
  });
});
