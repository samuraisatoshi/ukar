---- MODULE spec ----
EXTENDS Naturals

VARIABLES count

Init == count = 0

Next == count' = (count + 1) % 4

InvBounded == count <= 3
====
