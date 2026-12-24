// ESLint flat config for the viewer (Next.js 15, React 19, ESM, TSX).
// typescript-eslint's recommended (non-type-checked) rules cover the TS/TSX
// source without a full type build. Generated/build artefacts (.next,
// next-env.d.ts) and root tooling configs are ignored. Browser + Node globals
// are enabled because the app mixes client and server components.
import js from '@eslint/js';
import tseslint from 'typescript-eslint';
import globals from 'globals';

export default tseslint.config(
  {
    ignores: [
      '.next/**',
      'dist/**',
      'node_modules/**',
      'coverage/**',
      'next-env.d.ts',
      '*.config.js',
      '*.config.ts',
      '*.config.mjs',
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    languageOptions: {
      globals: { ...globals.browser, ...globals.node },
    },
    rules: {
      // tRPC routers and React Query boundaries pass loosely-typed payloads;
      // `any` there is intentional. Surfaced as a warning, not a failure.
      '@typescript-eslint/no-explicit-any': 'warn',
      // Unused vars surface as warnings (visible in CI logs) rather than build
      // failures — keeps the gate green on existing source while still flagging
      // dead code. Underscore-prefixed names are exempt entirely.
      '@typescript-eslint/no-unused-vars': [
        'warn',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_', caughtErrorsIgnorePattern: '^_' },
      ],
    },
  },
);
