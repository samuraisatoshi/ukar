package i18n

// Key identifies one catalog message. Values are plain dotted strings (not
// iota) so an unlocalized key prints something legible if ever surfaced raw.
type Key string

// cmd/ukar-install/main.go
const (
	KeyFlagUKARDir                    Key = "main.flag.ukar_dir"
	KeyFlagWorkspaceID               Key = "main.flag.workspace_id"
	KeyFlagCLI                       Key = "main.flag.cli"
	KeyFlagYes                       Key = "main.flag.yes"
	KeyFlagVersion                   Key = "main.flag.version"
	KeyFlagLang                      Key = "main.flag.lang"
	KeyFlagDoctor                    Key = "main.flag.doctor"
	KeyErrorPrefix                   Key = "main.error_prefix"
	KeyStepCheckPrereqs              Key = "main.step.check_prereqs"
	KeyStepInstallPrefix             Key = "main.step.install_prefix"
	KeyStepSetupEnv                  Key = "main.step.setup_env"
	KeyStepRegisterClaudeMCP         Key = "main.step.register_claude_mcp"
	KeyStepRegisterClaudeHooks       Key = "main.step.register_claude_hooks"
	KeyStepRegisterStatusline        Key = "main.step.register_statusline"
	KeyStepRegisterOpencodeMCP       Key = "main.step.register_opencode_mcp"
	KeyStepRegisterOpencodePlugin    Key = "main.step.register_opencode_plugin"
	KeyStepRegisterCursorMCP         Key = "main.step.register_cursor_mcp"
	KeyStepVerify                    Key = "main.step.verify"
	KeyErrorInvalidCLITargetTemplate Key = "main.error.invalid_cli_target"
	KeyPrereqOKTemplate              Key = "main.prereq.ok"
	KeyPrereqMissingTemplate         Key = "main.prereq.missing"
	KeyEnvCreated                    Key = "main.env.created"
	KeyRunPlainStepTemplate          Key = "main.runplain.step"
	KeyRunPlainFailTemplate          Key = "main.runplain.fail"
	KeyRunPlainOK                    Key = "main.runplain.ok"
	KeyRunPlainSummaryFailedTemplate Key = "main.runplain.summary_failed"
	KeyRunPlainSuccess               Key = "main.runplain.success"
)

// internal/installer/deps.go
const (
	KeyDepModelsName             Key = "deps.models.name"
	KeyDepTLCRSName              Key = "deps.tlcrs.name"
	KeyDepServiceName            Key = "deps.service.name"
	KeyDepGitDetail              Key = "deps.git.detail"
	KeyDepPostgresDetail         Key = "deps.postgres.detail"
	KeyDepNodeDetail             Key = "deps.node.detail"
	KeyDepClaudeCLIDetail        Key = "deps.claude_cli.detail"
	KeyDepOpencodeCLIDetail      Key = "deps.opencode_cli.detail"
	KeyDepOllamaDetail           Key = "deps.ollama.detail"
	KeyDepModelsDetail           Key = "deps.models.detail"
	KeyDepJqDetail               Key = "deps.jq.detail"
	KeyDepTLCRSDetail            Key = "deps.tlcrs.detail"
	KeyDepServiceDetail          Key = "deps.service.detail"
	KeyNpmUnavailable            Key = "deps.npm_unavailable"
	KeyPkgInstalledTemplate      Key = "deps.pkg_installed"
	KeyServiceScriptMissing      Key = "deps.service_script_missing"
	KeyServiceNodeMissing        Key = "deps.service_node_missing"
	KeyServiceInstallErrTemplate Key = "deps.service_install_err"
)

// internal/installer/pkgmgr.go
const (
	KeyPkgNoMappingTemplate  Key = "pkgmgr.no_mapping"
	KeyNoPkgManagerAvailable Key = "pkgmgr.none_available"
)

// internal/installer/ollama.go
const (
	KeyOllamaInstallErrTemplate     Key = "ollama.install_err"
	KeyOllamaActiveTemplate         Key = "ollama.active"
	KeyOllamaNotRespondingTemplate  Key = "ollama.not_responding"
	KeyOllamaNotInPath              Key = "ollama.not_in_path"
	KeyOllamaModelsPrefix           Key = "ollama.models_prefix"
	KeyOllamaDownloadFailedTemplate Key = "ollama.download_failed"
)

// internal/installer/postgres.go
const (
	KeyPgInstallErrTemplate        Key = "postgres.install_err"
	KeyPgInstalledNote             Key = "postgres.installed"
	KeyPgAlreadyPresentNote        Key = "postgres.already_present"
	KeyPgvectorOKNote              Key = "postgres.pgvector_ok"
	KeyRoleDbOKNote                Key = "postgres.role_db_ok"
	KeyPgDirNotFoundWindows        Key = "postgres.dir_not_found_windows"
	KeyPgvectorDownloadErrTemplate Key = "postgres.pgvector_download_err"
	KeyPgvectorZipOpenErrTemplate  Key = "postgres.pgvector_zip_open_err"
	KeyPgvectorExtractErrTemplate  Key = "postgres.pgvector_extract_err"
	KeyPgBinNotFoundWindows        Key = "postgres.bin_not_found_windows"
	KeyCreateRoleErrTemplate       Key = "postgres.create_role_err"
	KeyCreateDbErrTemplate         Key = "postgres.create_db_err"
	KeyMigrateBinMissingTemplate   Key = "postgres.migrate_bin_missing"
	KeyMigrationsErrTemplate       Key = "postgres.migrations_err"
	KeyMigrationsApplied           Key = "postgres.migrations_applied"
)

// internal/installer/verify.go
const (
	KeyBinMissingTemplate           Key = "verify.bin_missing"
	KeyBinOKPrefix                  Key = "verify.bin_ok_prefix"
	KeyClaudeConfigOK               Key = "verify.claude_config_ok"
	KeyPgWarnPrefix                 Key = "verify.pg_warn_prefix"
	KeyPgOK                         Key = "verify.pg_ok"
	KeyOllamaRespondingOK           Key = "verify.ollama_responding_ok"
	KeyOllamaUnavailableWarn        Key = "verify.ollama_unavailable_warn"
	KeyGitMissingWarn               Key = "verify.git_missing_warn"
	KeyGitIdentityNotConfiguredWarn Key = "verify.git_identity_not_configured_warn"
	KeyGitIdentityOKTemplate        Key = "verify.git_identity_ok"
	KeyNextStepClaudeLogin          Key = "verify.next_step_claude_login"
	KeyNextStepOpencodeLogin        Key = "verify.next_step_opencode_login"
	KeyNextStepStartCore            Key = "verify.next_step_start_core"
	KeyNextStepRestartCLI           Key = "verify.next_step_restart_cli"
	KeyVerifyFailedTemplate         Key = "verify.failed"
	KeyMigrateBinMissingShort       Key = "verify.migrate_bin_missing"
	KeyInvalidJSONTemplate          Key = "verify.invalid_json"
	KeyHookDanglingTemplate         Key = "verify.hook_dangling"
	KeyStatuslineDanglingTemplate   Key = "verify.statusline_dangling"

	KeyPgMigrationDirtyWarn                  Key = "verify.pg_migration_dirty_warn"
	KeyPgMigrationVersionUnknownWarnTemplate Key = "verify.pg_migration_version_unknown_warn"
	KeyPgMigrationBehindWarnTemplate         Key = "verify.pg_migration_behind_warn"
)

// internal/installer/env.go
const (
	KeyEnvFileHeaderComment1    Key = "env.header.comment1"
	KeyEnvFileHeaderComment2    Key = "env.header.comment2"
	KeyEnvReasoningModelComment Key = "env.reasoning_model.comment"
	KeyEnvPatchedTemplate       Key = "env.patched"
	KeyEnvAlreadyPatched        Key = "env.already_patched"
	KeyEnvCloudReasoningComment Key = "env.reasoning_model.cloud_comment"
)

// internal/installer/hardware.go + low-resource-host advisory (TUI/--yes)
const (
	KeyLowResourceDetectedDetail    Key = "hardware.low_resource.detected"
	KeyLowResourceAdvisoryTitle     Key = "hardware.advisory.title"
	KeyLowResourceAdvisoryBody      Key = "hardware.advisory.body"
	KeyLowResourceOptCloudLabel     Key = "hardware.advisory.opt_cloud.label"
	KeyLowResourceOptCloudDetail    Key = "hardware.advisory.opt_cloud.detail"
	KeyLowResourceOptSkipLabel      Key = "hardware.advisory.opt_skip.label"
	KeyLowResourceOptSkipDetail     Key = "hardware.advisory.opt_skip.detail"
	KeyLowResourceCloudKeyPrompt    Key = "hardware.advisory.cloud_key.prompt"
	KeyLowResourceCloudKeyHint      Key = "hardware.advisory.cloud_key.hint"
	KeyLowResourceYesModeWarning    Key = "hardware.advisory.yes_mode.warning"
	KeyOllamaCloudCredentialWritten Key = "hardware.advisory.cloud_credential_written"
)

// internal/installer/doctor.go
const (
	KeyDoctorDirtyMigrationDescription           Key = "doctor.dirty_migration.description"
	KeyDoctorDirtyMigrationDetail                Key = "doctor.dirty_migration.detail"
	KeyDoctorWorkspaceIDHardcodedDescription     Key = "doctor.workspace_id_hardcoded.description"
	KeyDoctorWorkspaceIDHardcodedDetailTemplate  Key = "doctor.workspace_id_hardcoded.detail"
	KeyDoctorEnvWorkspacePinDescription          Key = "doctor.env_workspace_pin.description"
	KeyDoctorEnvWorkspacePinDetailTemplate       Key = "doctor.env_workspace_pin.detail"
	KeyDoctorReasoningModelMissingDescription    Key = "doctor.reasoning_model_missing.description"
	KeyDoctorReasoningModelMissingDetailTemplate Key = "doctor.reasoning_model_missing.detail"

	KeyDoctorMigrationVersionUnknownDescription      Key = "doctor.migration_version_unknown.description"
	KeyDoctorMigrationVersionUnknownDetailTemplate   Key = "doctor.migration_version_unknown.detail"
	KeyDoctorMigrationBehindDescription              Key = "doctor.migration_behind.description"
	KeyDoctorMigrationBehindDetailTemplate           Key = "doctor.migration_behind.detail"
	KeyDoctorMigrationStatusUnreadableDescription    Key = "doctor.migration_status_unreadable.description"
	KeyDoctorMigrationStatusUnreadableDetailTemplate Key = "doctor.migration_status_unreadable.detail"
)

// cmd/ukar-install/main.go — relocation flow
const (
	KeyRelocatedNoticeTemplate            Key = "relocate.cli.notice"
	KeyRelocatePromptRemoveSourceTemplate Key = "relocate.cli.prompt_remove_source"
	KeyRelocateSourceRemovedTemplate      Key = "relocate.cli.source_removed"
	KeyRelocateSourceRemoveErrTemplate    Key = "relocate.cli.source_remove_err"
	KeyRelocateSourceKept                 Key = "relocate.cli.source_kept"
)

// cmd/ukar-install/main.go — doctor flow
const (
	KeyDoctorNoPriorInstall             Key = "doctor.cli.no_prior_install"
	KeyDoctorNoFindings                 Key = "doctor.cli.no_findings"
	KeyDoctorFindingHeaderTemplate      Key = "doctor.cli.finding_header"
	KeyDoctorDetailPrefixTemplate       Key = "doctor.cli.detail_prefix"
	KeyDoctorReinstallHint              Key = "doctor.cli.reinstall_hint"
	KeyDoctorPromptApplyFix             Key = "doctor.cli.prompt_apply_fix"
	KeyDoctorFixAppliedTemplate         Key = "doctor.cli.fix_applied"
	KeyDoctorFixErrorTemplate           Key = "doctor.cli.fix_error"
	KeyDoctorFixSkipped                 Key = "doctor.cli.fix_skipped"
	KeyDoctorHeadlessOfferPrompt        Key = "doctor.cli.headless_offer"
	KeyDoctorHeadlessLogPathPrompt      Key = "doctor.cli.headless_log_path_prompt"
	KeyDoctorHeadlessLogReadErrTemplate Key = "doctor.cli.headless_log_read_err"
	KeyDoctorHeadlessResultHeader       Key = "doctor.cli.headless_result_header"
	KeyDoctorHeadlessErrTemplate        Key = "doctor.cli.headless_err"
)

// internal/installer/doctor_headless.go
const (
	KeyHeadlessUnavailableErr              Key = "headless.unavailable_err"
	KeyHeadlessEnvUnavailable              Key = "headless.env_unavailable"
	KeyHeadlessPromptIntroTemplate         Key = "headless.prompt_intro"
	KeyHeadlessResponseLanguageInstruction Key = "headless.response_language"
)

// internal/installer/tui/{model,select}.go
const (
	KeyTuiCancelled            Key = "tui.cancelled"
	KeyTuiTitle                Key = "tui.title"
	KeyTuiInstallDirTemplate   Key = "tui.install_dir"
	KeyTuiSuccess              Key = "tui.success"
	KeyTuiSuccessHint          Key = "tui.success_hint"
	KeyTuiFailedTemplate       Key = "tui.failed"
	KeyTuiFailedHint           Key = "tui.failed_hint"
	KeyTuiQuitHint             Key = "tui.quit_hint"
	KeyTuiCLIQuestion          Key = "tui.cli_question"
	KeyTuiCLIOptClaudeDetail   Key = "tui.cli_opt.claude_detail"
	KeyTuiCLIOptOpencodeDetail Key = "tui.cli_opt.opencode_detail"
	KeyTuiCLIOptBothLabel      Key = "tui.cli_opt.both_label"
	KeyTuiCLIOptBothDetail     Key = "tui.cli_opt.both_detail"
	KeyTuiCLIOptCursorDetail   Key = "tui.cli_opt.cursor_detail"
	KeyTuiCLIOptAllLabel       Key = "tui.cli_opt.all_label"
	KeyTuiCLIOptAllDetail      Key = "tui.cli_opt.all_detail"
	KeyTuiCLIHint              Key = "tui.cli_hint"
	KeyTuiDepsTitle            Key = "tui.deps_title"
	KeyTuiDepsApprove          Key = "tui.deps_approve"
	KeyTuiAlreadyInstalled     Key = "tui.already_installed"
	KeyTuiDepsHintTemplate     Key = "tui.deps_hint"
)

// internal/installer/pg_probe.go, pg_bootstrap.go
const (
	KeyPgvectorMissingTemplate      Key = "postgres.pgvector_missing"
	KeyPgvectorEnableFailedTemplate Key = "postgres.pgvector_enable_failed"
	KeyPgvectorFixMacOS             Key = "postgres.pgvector_fix_macos"
	KeyPgvectorFixAptTemplate       Key = "postgres.pgvector_fix_apt"
	KeyPgvectorFixDnfTemplate       Key = "postgres.pgvector_fix_dnf"
	KeyPgvectorFixPacman            Key = "postgres.pgvector_fix_pacman"
	KeyPgvectorFixWindows           Key = "postgres.pgvector_fix_windows"
	KeyPgvectorFixGenericTemplate   Key = "postgres.pgvector_fix_generic"
	KeyPgServerUnreachableTemplate  Key = "postgres.server_unreachable"
	KeyPgProbeUnexpectedTemplate    Key = "postgres.probe_unexpected"
	KeyPgPortBusyTemplate           Key = "postgres.port_busy"
	KeyPgReusedNoteTemplate         Key = "postgres.reused_note"
	KeyPgReadyTimeoutTemplate       Key = "postgres.ready_timeout"
	KeyPgServicesStartErrTemplate   Key = "postgres.services_start_err"
	KeyBrewPrefixErrTemplate        Key = "postgres.brew_prefix_err"
	KeyBrewPrefixEmptyTemplate      Key = "postgres.brew_prefix_empty"
	KeyPgFatalPrefix                Key = "verify.pg_fatal_prefix"
	KeyPgUnknownValue               Key = "postgres.unknown_value"

	// Multi-protocol AI provider selection (flags + TUI)
	KeyFlagAIProvider               Key = "main.flag.ai_provider"
	KeyFlagAIModel                  Key = "main.flag.ai_model"
	KeyErrorInvalidAIProvider       Key = "main.error.invalid_ai_provider"
	KeyTuiAIProviderTitle           Key = "tui.ai_provider.title"
	KeyTuiAIProviderBody            Key = "tui.ai_provider.body"
	KeyTuiAIProviderKeyPromptFmt    Key = "tui.ai_provider.key_prompt"
	KeyTuiAIProviderKeyHint         Key = "tui.ai_provider.key_hint"
	KeyAIProviderAutoSkippedWarning Key = "hardware.advisory.ai_provider_skipped"
)
