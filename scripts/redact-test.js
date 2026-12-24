"use strict";
// EP-071 W4 test (CD-679): ukar-exec.redact tokeniza PII (sem vazamento).
// Rode: node scripts/redact-test.js
const { redact } = require("../mcp/ukar-exec");

const sample = JSON.stringify({
  user: "joao.silva@example.com",
  cpf: "123.456.789-09",
  phone: "+55 11 98765-4321",
  token: "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NSJ9.SflKxwRJSMeKKF2QT4fwpMeJf36POk",
  key: "-----BEGIN RSA PRIVATE KEY-----\nMIIBVgIBADANBgkqh\n-----END RSA PRIVATE KEY-----", // hygiene:synthetic-test-fixture
});

const out = redact(sample);
const leaks = [];
if (out.includes("@example.com")) leaks.push("email");
if (out.includes("123.456.789-09")) leaks.push("cpf");
if (out.includes("98765-4321")) leaks.push("phone");
if (out.includes("eyJhbG")) leaks.push("jwt");
if (out.includes("BEGIN RSA")) leaks.push("pem");
const tokensOk =
  /\[EMAIL_\d\]/.test(out) && /\[CPF_\d\]/.test(out) &&
  /\[PHONE_\d\]/.test(out) && /\[TOKEN_\d\]/.test(out) && out.includes("[PEM]");

if (leaks.length === 0 && tokensOk) {
  process.stdout.write("REDACT_PASS " + out + "\n");
  process.exit(0);
}
process.stderr.write("REDACT_FAIL leaks=[" + leaks.join(",") + "] tokensOk=" + tokensOk + " out=" + out + "\n");
process.exit(1);

