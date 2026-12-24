package extractor_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// ── helpers ───────────────────────────────────────────────────────────────────

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func findEntity(entities []domainmap.CodeEntity, name string) *domainmap.CodeEntity {
	for i := range entities {
		if entities[i].Name == name {
			return &entities[i]
		}
	}
	return nil
}

// anyRelKind returns true if any relation of the given kind exists.
func anyRelKind(rels []domainmap.Relation, kind domainmap.RelationKind) bool {
	for _, r := range rels {
		if r.Kind == kind {
			return true
		}
	}
	return false
}

// ── Python ────────────────────────────────────────────────────────────────────

func TestPythonExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "service.py", `
import os
from collections import defaultdict

class AuthService:
    def __init__(self):
        pass

    def authenticate(self, token):
        pass

def helper():
    pass
`)

	ext := extractor.NewPythonExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{
		Root: dir, WorkspaceID: "test",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	if findEntity(res.Entities, "AuthService") == nil {
		t.Error("expected entity AuthService")
	}
	if findEntity(res.Entities, "authenticate") == nil {
		t.Error("expected method entity authenticate")
	}
	if findEntity(res.Entities, "helper") == nil {
		t.Error("expected func entity helper")
	}
	if len(res.Entities) == 0 {
		t.Error("no entities extracted")
	}
}

func TestPythonExtractor_Inheritance(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "models.py", `
class Animal:
    pass

class Dog(Animal):
    pass
`)

	ext := extractor.NewPythonExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindEmbeds) {
		t.Error("expected embeds relation for Python inheritance")
	}
}

// ── TypeScript ────────────────────────────────────────────────────────────────

func TestTypeScriptExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "auth.ts", `
import { Injectable } from '@angular/core';

export interface IAuthService {
  login(token: string): boolean;
}

export class AuthService implements IAuthService {
  login(token: string): boolean { return true; }
}

export enum AuthStatus { Active, Inactive }

export type Token = string;

export async function createToken(): Promise<Token> {
  return '';
}
`)

	ext := extractor.NewTypeScriptExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"IAuthService", "AuthService", "AuthStatus", "Token", "createToken"} {
		if !names[want] {
			t.Errorf("missing entity %q", want)
		}
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindImplements) {
		t.Error("expected implements relation for AuthService → IAuthService")
	}
}

// ── Kotlin ────────────────────────────────────────────────────────────────────

func TestKotlinExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Repo.kt", `
import kotlinx.coroutines.Dispatchers

interface UserRepository {
    suspend fun findById(id: Long): User?
}

class UserRepositoryImpl(private val db: Database) : UserRepository {
    override suspend fun findById(id: Long): User? = db.query(id)
}

data class User(val id: Long, val name: String)
`)

	ext := extractor.NewKotlinExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"UserRepository", "UserRepositoryImpl", "User"} {
		if !names[want] {
			t.Errorf("missing entity %q", want)
		}
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindImplements) {
		t.Error("expected implements relation for Kotlin class → interface")
	}
}

// ── Rust ──────────────────────────────────────────────────────────────────────

func TestRustExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "lib.rs", `
use std::fmt;

pub trait Display {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result;
}

pub struct Point {
    x: f64,
    y: f64,
}

impl Display for Point {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        write!(f, "({}, {})", self.x, self.y)
    }
}

pub enum Color { Red, Green, Blue }

pub fn distance(a: &Point, b: &Point) -> f64 { 0.0 }
`)

	ext := extractor.NewRustExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"Display", "Point", "Color", "distance"} {
		if !names[want] {
			t.Errorf("missing entity %q", want)
		}
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindImplements) {
		t.Error("expected implements relation from impl Display for Point")
	}
}

// ── Swift ─────────────────────────────────────────────────────────────────────

func TestSwiftExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Service.swift", `
import Foundation

protocol Authenticatable {
    func authenticate(token: String) -> Bool
}

public class AuthService: Authenticatable {
    public func authenticate(token: String) -> Bool { return true }
}

struct Config {
    var apiKey: String
}

enum NetworkError: Error {
    case timeout
    case unauthorized
}
`)

	ext := extractor.NewSwiftExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"Authenticatable", "AuthService", "Config", "NetworkError"} {
		if !names[want] {
			t.Errorf("missing entity %q", want)
		}
	}
}

// ── Dart ──────────────────────────────────────────────────────────────────────

func TestDartExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "auth.dart", `
import 'package:flutter/material.dart';

abstract class Repository {
  Future<User?> findById(String id);
}

class UserRepository extends Repository {
  @override
  Future<User?> findById(String id) async => null;
}

mixin Logging {
  void log(String msg) {}
}

enum Status { active, inactive }
`)

	ext := extractor.NewDartExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"Repository", "UserRepository", "Logging", "Status"} {
		if !names[want] {
			t.Errorf("missing entity %q", want)
		}
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindEmbeds) {
		t.Error("expected embeds relation for UserRepository extends Repository")
	}
}

// ── C ─────────────────────────────────────────────────────────────────────────

func TestCExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "types.h", `
#include <stddef.h>
#include "config.h"

struct Point {
    float x;
    float y;
};

typedef unsigned long size_t;

enum Color { RED, GREEN, BLUE };

int add(int a, int b);
void init(struct Point *p);
`)

	ext := extractor.NewCExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"Point", "Color", "add", "init"} {
		if !names[want] {
			t.Errorf("missing entity %q", want)
		}
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindImports) {
		t.Error("expected imports relation for #include directives")
	}
}

// ── C++ ───────────────────────────────────────────────────────────────────────

func TestCppExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "service.cpp", `
#include <string>
#include "base.hpp"

namespace app {

class IRepository {
public:
    virtual ~IRepository() = default;
};

class UserRepository : public IRepository {
public:
    void save(const std::string& name);
};

struct Config {
    int maxRetries;
};

enum class Status { Active, Inactive };

}
`)

	ext := extractor.NewCppExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"IRepository", "UserRepository", "Config", "Status"} {
		if !names[want] {
			t.Errorf("missing entity %q", want)
		}
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindEmbeds) {
		t.Error("expected embeds relation for UserRepository : public IRepository")
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindImports) {
		t.Error("expected imports relation for #include directives")
	}
}

// ── C# ────────────────────────────────────────────────────────────────────────

func TestCSharpExtractor_BasicEntities(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Auth.cs", `
using System;
using System.Collections.Generic;

namespace MyApp.Auth;

public interface IAuthService {
    bool Authenticate(string token);
}

public class AuthService : BaseService, IAuthService {
    public bool Authenticate(string token) { return true; }
    public string GetUser() { return ""; }
}

public record UserRecord(string Name, string Email);
`)

	ext := extractor.NewCSharpExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}

	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"IAuthService", "AuthService", "UserRecord"} {
		if !names[want] {
			t.Errorf("missing entity %q", want)
		}
	}
	if !anyRelKind(res.Relations, domainmap.RelationKindImplements) {
		t.Error("expected implements relation for AuthService → IAuthService")
	}
}

// ── Empty root returns no error ───────────────────────────────────────────────

func TestPolyglotExtractors_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	opts := domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"}

	for _, e := range []domainmap.Extractor{
		extractor.NewPythonExtractor(),
		extractor.NewTypeScriptExtractor(),
		extractor.NewKotlinExtractor(),
		extractor.NewRustExtractor(),
		extractor.NewSwiftExtractor(),
		extractor.NewDartExtractor(),
		extractor.NewCExtractor(),
		extractor.NewCppExtractor(),
		extractor.NewCSharpExtractor(),
	} {
		res, err := e.Extract(ctx, opts)
		if err != nil {
			t.Errorf("%T.Extract on empty dir: %v", e, err)
		}
		if len(res.Entities) != 0 {
			t.Errorf("%T: expected 0 entities on empty dir, got %d", e, len(res.Entities))
		}
	}
}

// TestTypeScriptExtractor_OversizedLineSkipped verifies that a .ts file whose
// single line exceeds maxScanLineBytes (minified/generated) is silently skipped
// and does not abort extraction of other files in the same directory.
func TestTypeScriptExtractor_OversizedLineSkipped(t *testing.T) {
	dir := t.TempDir()

	// A minified file: one line of 2 MiB — exceeds maxScanLineBytes (1 MiB).
	bigLine := "export const x = " + string(make([]byte, 2<<20)) + ";"
	writeFile(t, dir, "minified.js", bigLine)

	// A normal file in the same directory that should still be extracted.
	writeFile(t, dir, "normal.ts", "export class MyService {}\n")

	ctx := context.Background()
	opts := domainmap.ExtractOptions{Root: dir, WorkspaceID: "test"}

	res, err := extractor.NewTypeScriptExtractor().Extract(ctx, opts)
	if err != nil {
		t.Fatalf("Extract returned unexpected error: %v", err)
	}
	if findEntity(res.Entities, "MyService") == nil {
		t.Error("expected MyService entity from normal.ts but not found")
	}
}
