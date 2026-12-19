/**
 * @file eslint.config.mjs
 * @description ESLint flat config, as Drift's: typescript-eslint recommended plus React hooks; `any` and ts-ignore are errors, and lucide-react may not be imported (every icon is a Drift line drawing).
 */
import js from '@eslint/js';
import globals from 'globals';
import reactHooks from 'eslint-plugin-react-hooks';
import reactRefresh from 'eslint-plugin-react-refresh';
import tseslint from 'typescript-eslint';

// Modules that moved to Frameer: a copy in the app is refused, so the app imports the shared one.
const FRAMEER_OWNED = ['api/authStorage'];

export default tseslint.config(
  { ignores: ['dist', 'coverage', 'frameer', 'src/routeTree.gen.ts'] },
  {
    extends: [js.configs.recommended, ...tseslint.configs.recommended],
    files: ['**/*.{ts,tsx}'],
    languageOptions: {
      ecmaVersion: 2022,
      globals: globals.browser,
    },
    plugins: {
      'react-hooks': reactHooks,
      'react-refresh': reactRefresh,
    },
    rules: {
      ...reactHooks.configs.recommended.rules,
      'react-refresh/only-export-components': ['warn', { allowConstantExport: true }],
      '@typescript-eslint/no-explicit-any': 'error',
      '@typescript-eslint/ban-ts-comment': 'error',
      '@typescript-eslint/no-non-null-assertion': 'error',
      'no-restricted-syntax': ['error', { selector: 'ExportDefaultDeclaration', message: 'Use named exports (AGENTS.md).' }],
      // Every UI icon is a Drift line drawing (icons/chrome). Yard has no custom icons, so nothing in the app draws Lucide; the package stays only because Frameer's custom-icon path imports it.
      'no-restricted-imports': [
        'error',
        {
          paths: [{ name: 'lucide-react', message: 'Icons come from @/icons/chrome (Drift line drawings). Add a name there, or draw a missing icon in Frameer’s icons/line set.' }],
          patterns: [
            { group: ['lucide-react/*'], message: 'Icons come from @/icons/chrome (Drift line drawings), not from Lucide’s files.' },
            {
              regex: `^(@/|\\.{1,2}/).*(${FRAMEER_OWNED.join('|')})(/.*)?$`,
              message: 'This module lives in Frameer. Import it from @frameer/... instead of keeping a copy in the app.',
            },
          ],
        },
      ],
    },
  },
  {
    // Route files and config files are where tools require default exports.
    files: ['src/routes/**', '*.config.ts'],
    rules: { 'no-restricted-syntax': 'off' },
  },
);
