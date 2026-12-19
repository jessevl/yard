/**
 * @file AppsCard.empty.test.tsx
 * @description Overview's Apps card with no apps shows the dashed apps scene and keeps its New app link.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { AppsCard } from './OverviewCards';

describe('AppsCard with no apps', () => {
  it('shows the dashed scene, the words and the New app link', () => {
    const { container } = render(<AppsCard apps={[]} total={0} containers={0} />);
    expect(screen.getByText('No apps yet')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'New app' })).toHaveAttribute('href', '/apps/new');
    expect(container.querySelector('[data-empty-own]')).not.toBeNull();
  });
});
