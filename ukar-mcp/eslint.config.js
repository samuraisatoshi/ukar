// ESLint flat config for ukar-mcp (ESM, Node-only, no JSX).
// Uses typescript-eslint's recommended (non-type-checked) rules so lint stays
// fast and does not require a full type build. Generated/build artefacts and
// root tooling configs are ignored. Rules that would trip clean existing source
// are relaxed deliberately (see comments) — tighten as the codebase allows.
import js from '@eslint/js';
import tseslint from 'typescript-eslint';

export default tseslint.config(
  {
    ignores: [
      'dist/**',
      'node_modules/**',
      'coverage/**',
      'examples/**',
      'scripts/**',
      '*.config.js',
      '*.config.ts',
      '*.config.mjs',
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    rules: {
      // The MCP layer forwards loosely-typed tool payloads over HTTP; `any` at
      // those boundaries is intentional. Surfaced as a warning, not a failure.
      '@typescript-eslint/no-explicit-any': 'warn',
      // Unused vars surface as warnings (visible in CI logs) rather than build
      // failures — keeps the gate green on existing test helpers while still
      // flagging dead code. Underscore-prefixed names are exempt entirely.
      '@typescript-eslint/no-unused-vars': [
        'warn',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_', caughtErrorsIgnorePattern: '^_' },
      ],
    },
  },
);
