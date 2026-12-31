// @vitest-environment jsdom
import * as React from 'react';
import { cleanup, render } from '@testing-library/react';
import { composeStories, setProjectAnnotations } from '@storybook/react-vite';
import { afterEach, describe, expect, it, vi } from 'vitest';
import preview from '../.storybook/preview';

afterEach(cleanup);
setProjectAnnotations(preview);

const storyModules = import.meta.glob<Parameters<typeof composeStories>[0]>('./**/*.stories.tsx', {
  eager: true,
});

describe('Storybook stories render without errors', () => {
  for (const [file, storyModule] of Object.entries(storyModules)) {
    const stories = composeStories(storyModule);

    for (const [name, Story] of Object.entries(stories)) {
      it(`${file} / ${name}`, () => {
        const errors: unknown[] = [];
        const consoleError = vi.spyOn(console, 'error').mockImplementation((...args) => {
          errors.push(args[0]);
        });

        try {
          const { unmount } = render(React.createElement(Story as React.ComponentType), {
            onCaughtError: (error) => errors.push(error),
            onRecoverableError: (error) => errors.push(error),
          });
          unmount();
          expect(errors).toEqual([]);
        } finally {
          consoleError.mockRestore();
        }
      });
    }
  }
});
