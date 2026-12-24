# Design rules

## Design
Use the hexagonal architecture. The domain has zero external dependencies. Ports live in the domain. Adapters live outside it. Wire them only at the composition root.
Apply all five SOLID principles in every module.
Apply DDD. Value objects are immutable. Entities change only through domain methods. No context imports another context, except the composition root.
Keep each source file at 540 lines or fewer. Split by single responsibility before the limit.
Throw with context and show a useful message. Never use a fallback or a mock to hide an error. This covers a missing credential, a bad config and a broken dependency.
Never take a "simpler approach" that bypasses these rules.
Keep a code comment to 2 lines. Put a longer note in a vault .md file, and keep only its path in the code.
Inspect the existing code before you change it.
Design vocabulary: deep module, change amplification, broken window, tactical and strategic, cognitive load.
