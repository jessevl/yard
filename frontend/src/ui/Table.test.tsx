/**
 * @file Table.test.tsx
 * @description Clickable rows and the "…" menu: the name is a real button that opens, a click on the row opens too but not a click on another control in it, the menu follows the menu pattern (roles, arrows, Escape returns focus, selecting closes and acts), and a row without onOpen is not interactive.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { RowMenu } from './RowMenu';
import { Cell, NameCell, Row, Table } from './Table';

function rows(onOpen: () => void, onRestart: () => void, onRemove: () => void) {
  render(
    <Table columns="1fr 40px" headers={['Name', '']} label="Things">
      <Row testId="row" onOpen={onOpen}>
        <NameCell title="Immich" meta="image" onOpen={onOpen} />
        <Cell>
          <RowMenu
            label="Immich actions"
            items={[
              { label: 'Restart', onSelect: onRestart },
              { label: 'Remove…', danger: true, onSelect: onRemove },
            ]}
          />
        </Cell>
      </Row>
    </Table>,
  );
}

describe('clickable rows', () => {
  it('opens from the name button and from the row, but not from the menu button', () => {
    const open = vi.fn();
    rows(open, vi.fn(), vi.fn());
    fireEvent.click(screen.getByRole('button', { name: 'Immich' }));
    expect(open).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByTestId('row'));
    expect(open).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole('button', { name: 'Immich actions' }));
    expect(open).toHaveBeenCalledTimes(2);
  });

  it('has no button and no pointer on a row without onOpen', () => {
    render(
      <Table columns="1fr" headers={['Name']} label="Things">
        <Row testId="plain">
          <NameCell title="Plain" />
        </Row>
      </Table>,
    );
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
    expect(screen.getByTestId('plain').className).not.toContain('cursor-pointer');
  });
});

describe('RowMenu', () => {
  it('opens a menu, moves with the arrows, runs the chosen item and returns focus', () => {
    const restart = vi.fn();
    const remove = vi.fn();
    rows(vi.fn(), restart, remove);
    const trigger = screen.getByRole('button', { name: 'Immich actions' });
    expect(trigger).toHaveAttribute('aria-haspopup', 'menu');
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    const items = screen.getAllByRole('menuitem');
    expect(items.map((i) => i.textContent)).toEqual(['Restart', 'Remove…']);
    expect(items[0]).toHaveFocus();
    fireEvent.keyDown(items[0] as HTMLElement, { key: 'ArrowDown' });
    expect(items[1]).toHaveFocus();
    fireEvent.keyDown(items[1] as HTMLElement, { key: 'ArrowDown' });
    expect(items[0]).toHaveFocus();
    fireEvent.click(items[1] as HTMLElement);
    expect(remove).toHaveBeenCalled();
    expect(restart).not.toHaveBeenCalled();
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it('closes on Escape and on a click outside', () => {
    rows(vi.fn(), vi.fn(), vi.fn());
    const trigger = screen.getByRole('button', { name: 'Immich actions' });
    fireEvent.click(trigger);
    fireEvent.keyDown(screen.getAllByRole('menuitem')[0] as HTMLElement, { key: 'Escape' });
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
    fireEvent.click(trigger);
    fireEvent.mouseDown(document.body);
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
  });
});

describe('column alignment', () => {
  it('right-aligns the header and cells of the columns asked for', () => {
    render(
      <Table label="Numbers" columns="1fr 80px" headers={['Name', 'Memory']} align={[undefined, 'right']}>
        <Row>
          <Cell>App</Cell>
          <Cell align="right">1.2 GB</Cell>
        </Row>
      </Table>,
    );
    expect(screen.getByRole('columnheader', { name: 'Memory' }).className).toContain('text-right');
    expect(screen.getByRole('columnheader', { name: 'Name' }).className).not.toContain('text-right');
    expect(screen.getByText('1.2 GB').className).toContain('text-right');
    expect(screen.getByText('App').className).not.toContain('text-right');
  });
});

describe('phone stacking', () => {
  it('gives every value after the name its column header as data-label, and none to the name or the actions', () => {
    render(
      <Table columns="1fr 1fr 40px" headers={['Name', 'Status', '']} label="Things">
        <Row testId="row">
          <NameCell title="Immich" />
          <Cell>Running</Cell>
          <Cell>…</Cell>
        </Row>
      </Table>,
    );
    const cells = screen.getAllByRole('cell');
    expect(cells[0]?.getAttribute('data-label')).toBeNull();
    expect(cells[1]?.getAttribute('data-label')).toBe('Status');
    expect(cells[2]?.getAttribute('data-label')).toBeNull();
  });

  it('leaves a table that draws its own phone layout (minWidth 0) alone', () => {
    render(
      <Table columns="1fr 1fr" headers={['Name', 'Status']} label="Things" minWidth={0}>
        <Row>
          <NameCell title="Immich" />
          <Cell>Running</Cell>
        </Row>
      </Table>,
    );
    expect(screen.getAllByRole('cell')[1]?.getAttribute('data-label')).toBeNull();
  });
});
