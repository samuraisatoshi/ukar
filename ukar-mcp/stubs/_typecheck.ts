// Type-level verification for the generated stub catalog (EP-071 W1).
// Compiled via `tsc -p stubs/tsconfig.json`; never shipped/executed.
// Survives regeneration: gen-stubs.ts only clears stubs/<server>/, not this file.

import type { Input as CardCreate } from "./ukar-kanban/kanban_card_create.js";

// A valid input type-checks against the generated stub.
const valid = { id: "CD-1", workspace_id: "WS", title: "pilot" } satisfies CardCreate;
void valid;

// A missing required field is a type error (enforced: an unused @ts-expect-error
// would itself fail the compile, so this asserts the required-ness is real).
// @ts-expect-error — required "title" is absent
const invalid = { id: "CD-1", workspace_id: "WS" } satisfies CardCreate;
void invalid;
