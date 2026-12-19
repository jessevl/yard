/**
 * @file SectionEmpty.test.tsx
 * @description The apps, backups and people pages show their own dashed scene when empty; other pages show the root picture of their kind. The words are always the page's own.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { YardEmptyPictures } from '@/pictures/empty';
import { SectionEmpty } from './SectionEmpty';

describe('SectionEmpty', () => {
  it.each(['apps', 'backups', 'people', 'alerts'] as const)('keeps the %s words and draws a picture in the slot', (page) => {
    const { container } = render(
      <YardEmptyPictures>
        <SectionEmpty page={page} />
      </YardEmptyPictures>,
    );
    expect(screen.getByTestId(`empty-${page}`)).toBeInTheDocument();
    expect(container.querySelector('[data-empty-own]')).not.toBeNull();
  });
});
