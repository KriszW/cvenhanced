import { act, renderHook } from '@testing-library/react';
import { useReducer } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/shared/api/errors';
import { sampleDocument } from '@/test/cv';
import { editorReducer, initialState, saveStatus } from './editorReducer';
import { autosaveDelay, useAutosave, type SaveRequest, type SaveResult } from './useAutosave';

interface Pending {
  request: SaveRequest;
  resolve: (r: SaveResult) => void;
  reject: (e: unknown) => void;
}

function setup(revision = 0, blocked = false) {
  const calls: Pending[] = [];
  const save = vi.fn(
    (request: SaveRequest) =>
      new Promise<SaveResult>((resolve, reject) => {
        calls.push({ request, resolve, reject });
      }),
  );
  const hook = renderHook(
    ({ blocked: b }) => {
      const [state, dispatch] = useReducer(
        editorReducer,
        initialState(sampleDocument(), revision, revision === 0, null),
      );
      const { flush } = useAutosave({ state, dispatch, save, blocked: b });
      return { state, dispatch, flush };
    },
    { initialProps: { blocked } },
  );
  const rename = (name: string) => {
    act(() => {
      hook.result.current.dispatch({ type: 'edit', update: (d) => ({ ...d, basics: { ...d.basics, name } }) });
    });
  };
  return { hook, calls, save, rename };
}

describe('autosave', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('saves once, a moment after the last edit, with the loaded revision', async () => {
    const { hook, calls, rename } = setup(0);
    rename('K');
    rename('Ki');
    act(() => {
      vi.advanceTimersByTime(autosaveDelay - 10);
    });
    rename('Kim');
    act(() => {
      vi.advanceTimersByTime(autosaveDelay - 10);
    });
    expect(calls).toHaveLength(0);
    act(() => {
      vi.advanceTimersByTime(20);
    });
    expect(calls).toHaveLength(1);
    expect(calls[0]?.request.revision).toBe(0);
    expect(calls[0]?.request.document.basics.name).toBe('Kim');
    expect(saveStatus(hook.result.current.state, false)).toBe('saving');
    await act(async () => {
      calls[0]?.resolve({ revision: 1, updated_at: '2026-11-28T09:00:00Z' });
      await Promise.resolve();
    });
    expect(hook.result.current.state.revision).toBe(1);
    expect(saveStatus(hook.result.current.state, false)).toBe('saved');
  });

  it('saves an edit made during a save next, on top of the new revision', async () => {
    const { hook, calls, rename } = setup(4);
    rename('First');
    act(() => {
      vi.advanceTimersByTime(autosaveDelay);
    });
    rename('Second');
    act(() => {
      vi.advanceTimersByTime(autosaveDelay * 2);
    });
    expect(calls).toHaveLength(1); // one save at a time
    await act(async () => {
      calls[0]?.resolve({ revision: 5, updated_at: '2026-11-28T09:00:00Z' });
      await Promise.resolve();
    });
    act(() => {
      vi.advanceTimersByTime(autosaveDelay);
    });
    expect(calls).toHaveLength(2);
    expect(calls[1]?.request.revision).toBe(5);
    expect(calls[1]?.request.document.basics.name).toBe('Second');
    await act(async () => {
      calls[1]?.resolve({ revision: 6, updated_at: '2026-11-28T09:00:02Z' });
      await Promise.resolve();
    });
    expect(saveStatus(hook.result.current.state, false)).toBe('saved');
  });

  it('stops after a conflict and does not save what the backend would refuse', async () => {
    const { hook, calls, rename } = setup(2, true);
    rename('');
    act(() => {
      vi.advanceTimersByTime(autosaveDelay * 3);
    });
    expect(calls).toHaveLength(0);
    hook.rerender({ blocked: false });
    act(() => {
      vi.advanceTimersByTime(autosaveDelay);
    });
    expect(calls).toHaveLength(1);
    await act(async () => {
      calls[0]?.reject(new ApiError({ kind: 'api', httpStatus: 409, statusName: 'CV_REVISION_CONFLICT' }));
      await Promise.resolve();
    });
    expect(saveStatus(hook.result.current.state, false)).toBe('conflict');
    rename('more');
    act(() => {
      vi.advanceTimersByTime(autosaveDelay * 3);
    });
    expect(calls).toHaveLength(1);
  });

  it('flushes pending edits at once', async () => {
    const { hook, calls, rename } = setup(1);
    rename('Now');
    let flushed: Promise<boolean> = Promise.resolve(false);
    act(() => {
      flushed = hook.result.current.flush();
    });
    await act(async () => {
      await Promise.resolve();
    });
    expect(calls).toHaveLength(1);
    let result = false;
    await act(async () => {
      calls[0]?.resolve({ revision: 2, updated_at: '2026-11-28T09:00:00Z' });
      result = await flushed;
    });
    expect(result).toBe(true);
    expect(calls).toHaveLength(1);
  });
});
