# Policy-side correctness suite. The Go-side policy_test.go runs this
# against edr.rego + the data bundle via the OPA tester library
# (semantics match `opa test policy/` exactly, no CLI required) and
# fails the build on any failing case. Numeric coverage is not gated
# in wave 1; the matrix below + engine_test.go's Go-side cells form
# the correctness floor.
#
# Each test pins one concrete (role, action, resource) decision so a
# Rego edit that subtly changes the matrix shows up here immediately
# rather than only at the chokepoint integration tests.

package edr.authz_test

import data.edr.authz
import rego.v1

# --- super_admin: granted everything via the "*" wildcard. ----------

test_super_admin_can_isolate_host if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "super_admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": true,
		},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": true, "reason": "granted"}
}

test_super_admin_can_read_audit if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "super_admin", "scope_type": "global", "scope_id": "*"}]},
		"action": "audit.read",
		"resource": {"type": "audit", "id": "*"},
	}
	d.allow == true
}

# --- admin: granted host + alert + user actions, NOT audit.read. ----

# Inviting needs a fresh sign-in (issue #1575), so this admin signed in recently.
test_admin_can_invite_user if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}], "session_fresh": true},
		"action": "user.invite",
		"resource": {"type": "user", "id": "newbie@example.com"},
	}
	d.allow == true
}

test_admin_cannot_read_audit if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}]},
		"action": "audit.read",
		"resource": {"type": "audit", "id": "*"},
	}
	d == {"allow": false, "reason": "no_matching_rule"}
}

# tracing.manage is held by admin + super_admin (issue #374), mirroring sso.manage; analysts/auditors do not get it.
test_admin_can_manage_tracing if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}]},
		"action": "tracing.manage",
		"resource": {"type": "tracing_config"},
	}
	d.allow == true
}

test_analyst_cannot_manage_tracing if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "analyst", "scope_type": "global", "scope_id": "*"}]},
		"action": "tracing.manage",
		"resource": {"type": "tracing_config"},
	}
	d == {"allow": false, "reason": "no_matching_rule"}
}

# --- senior_analyst: destructive actions allowed, audit.read denied. -

test_senior_analyst_can_kill_process if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "senior_analyst", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": true,
		},
		"action": "host.kill_process",
		"resource": {"type": "host", "id": "abc"},
	}
	d.allow == true
}

test_senior_analyst_cannot_read_audit if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "senior_analyst", "scope_type": "global", "scope_id": "*"}]},
		"action": "audit.read",
		"resource": {"type": "audit", "id": "*"},
	}
	d == {"allow": false, "reason": "no_matching_rule"}
}

# --- analyst: read + comment only, no destructive actions. ----------

test_analyst_can_comment_alert if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "analyst", "scope_type": "global", "scope_id": "*"}]},
		"action": "alert.comment",
		"resource": {"type": "alert", "id": "12"},
	}
	d.allow == true
}

test_analyst_cannot_isolate_host if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "analyst", "scope_type": "global", "scope_id": "*"}]},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d.allow == false
}

# --- auditor: investigative reads + audit.read, nothing else. -------

test_auditor_can_read_audit if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "auditor", "scope_type": "global", "scope_id": "*"}]},
		"action": "audit.read",
		"resource": {"type": "audit", "id": "*"},
	}
	d.allow == true
}

test_auditor_cannot_acknowledge_alert if {
	d := authz.decision with input as {
		"actor": {"roles": [{"role_id": "auditor", "scope_type": "global", "scope_id": "*"}]},
		"action": "alert.acknowledge",
		"resource": {"type": "alert", "id": "12"},
	}
	d.allow == false
}

# --- Wave-1 scope behaviour: host-scope binding is persisted but
#     denied with scope_not_yet_supported when no deployment-wide
#     binding would have granted it.

test_host_scope_only_denied_with_distinct_reason if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "host", "scope_id": "abc"}],
		},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": false, "reason": "scope_not_yet_supported"}
}

# When BOTH a deployment-wide binding AND a host-scope binding exist
# and the deployment-wide one would grant, the deployment grant wins
# - the scope_not_yet_supported branch must NOT fire and shadow it.

test_global_grant_wins_over_host_scope_deny if {
	d := authz.decision with input as {
		"actor": {
			"roles": [
				{"role_id": "admin", "scope_type": "global", "scope_id": "*"},
				{"role_id": "admin", "scope_type": "host", "scope_id": "abc"},
			],
			"session_fresh": true,
		},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": true, "reason": "granted"}
}

# --- Reauth window: destructive actions deny with reauth_required
#     when the role grants the action but session freshness is stale.
#     Lower severities pass through.

test_admin_can_isolate_host_when_session_fresh if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": true,
		},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": true, "reason": "granted"}
}

test_admin_isolate_host_denied_when_stale if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": false, "reason": "reauth_required"}
}

test_admin_kill_process_denied_when_stale if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "host.kill_process",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": false, "reason": "reauth_required"}
}

test_admin_run_script_denied_when_stale if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "host.run_script",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": false, "reason": "reauth_required"}
}

# Every application control write is reauth-gated (issue #1575); reading the policies is not.

app_control_writes := {
	"application_control.rule_create", "application_control.rule_update",
	"application_control.rule_delete", "application_control.rule_bulk_upsert",
	"application_control.policy_create", "application_control.policy_update",
	"application_control.policy_delete",
}

test_admin_app_control_writes_denied_when_stale if {
	every action in app_control_writes {
		d := authz.decision with input as {
			"actor": {
				"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
				"session_fresh": false,
			},
			"action": action,
			"resource": {"type": "application_control"},
		}
		d == {"allow": false, "reason": "reauth_required"}
	}
}

test_admin_app_control_writes_allowed_when_fresh if {
	every action in app_control_writes {
		d := authz.decision with input as {
			"actor": {
				"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
				"session_fresh": true,
			},
			"action": action,
			"resource": {"type": "application_control"},
		}
		d == {"allow": true, "reason": "granted"}
	}
}

test_admin_app_control_read_unaffected_by_stale_session if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "application_control.read",
		"resource": {"type": "application_control"},
	}
	d == {"allow": true, "reason": "granted"}
}

# The access settings (issue #1575): user, invite and service-account writes always need a fresh
# session; sign-in and webhook settings only for a write, since their action also gates reading them.

access_writes := {
	{"action": "user.manage", "resource": {"type": "user"}},
	{"action": "user.invite", "resource": {"type": "user"}},
	{"action": "service_account.create", "resource": {"type": "service_account"}},
	{"action": "service_account.rotate", "resource": {"type": "service_account"}},
	{"action": "service_account.revoke", "resource": {"type": "service_account"}},
	{"action": "sso.manage", "resource": {"type": "sso_config", "write": true}},
	{"action": "webhook.manage", "resource": {"type": "webhook", "write": true}},
}

test_admin_access_writes_denied_when_stale if {
	every req in access_writes {
		d := authz.decision with input as {
			"actor": {
				"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
				"session_fresh": false,
			},
			"action": req.action,
			"resource": req.resource,
		}
		d == {"allow": false, "reason": "reauth_required"}
	}
}

test_admin_access_writes_allowed_when_fresh if {
	every req in access_writes {
		d := authz.decision with input as {
			"actor": {
				"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
				"session_fresh": true,
			},
			"action": req.action,
			"resource": req.resource,
		}
		d == {"allow": true, "reason": "granted"}
	}
}

test_admin_reads_sso_and_webhooks_on_a_stale_session if {
	every req in {
		{"action": "sso.manage", "resource": {"type": "sso_config"}},
		{"action": "webhook.manage", "resource": {"type": "webhook"}},
		{"action": "user.read", "resource": {"type": "user"}},
		{"action": "service_account.read", "resource": {"type": "service_account"}},
	} {
		d := authz.decision with input as {
			"actor": {
				"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
				"session_fresh": false,
			},
			"action": req.action,
			"resource": req.resource,
		}
		d == {"allow": true, "reason": "granted"}
	}
}

# --- Service-account exemption: the reauth gate is a human-interactive-session
#     control and does not apply to a non-interactive service-account actor. A
#     service account is never session_fresh; the chokepoint exempts it by
#     identity (auth_method), so a destructive action turns solely on its role.

test_service_account_isolate_host_allowed_without_fresh_session if {
	d := authz.decision with input as {
		"actor": {
			"auth_method": "service_account",
			"roles": [{"role_id": "senior_analyst", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": true, "reason": "granted"}
}

test_service_account_without_grant_denied_no_matching_rule if {
	d := authz.decision with input as {
		"actor": {
			"auth_method": "service_account",
			"roles": [{"role_id": "analyst", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": false, "reason": "no_matching_rule"}
}

# Critical-severity alert.resolve is reauth-gated; lower severities
# pass through even with a stale session. The handler is responsible
# for fetching alert.severity before the gate.

test_admin_resolve_critical_alert_denied_when_stale if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "alert.resolve",
		"resource": {"type": "alert", "id": "12", "severity": "critical"},
	}
	d == {"allow": false, "reason": "reauth_required"}
}

test_admin_resolve_high_alert_allowed_when_stale if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "alert.resolve",
		"resource": {"type": "alert", "id": "12", "severity": "high"},
	}
	d == {"allow": true, "reason": "granted"}
}

# Critical defense-in-depth: an analyst (no role granting host.isolate)
# hitting the destructive surface MUST see no_matching_rule, not
# reauth_required. Otherwise the wire response leaks role information
# to a probing attacker.

test_analyst_isolate_host_says_no_matching_rule_not_reauth if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "analyst", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "host.isolate",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": false, "reason": "no_matching_rule"}
}

# Reads + non-destructive lifecycle actions are NOT reauth-gated even
# when the actor's session is stale - the freshness window applies
# only to the destructive set.

test_admin_read_host_unaffected_by_stale_session if {
	d := authz.decision with input as {
		"actor": {
			"roles": [{"role_id": "admin", "scope_type": "global", "scope_id": "*"}],
			"session_fresh": false,
		},
		"action": "host.read",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": true, "reason": "granted"}
}

# --- No matching role: empty bindings deny with no_matching_rule. ---

test_actor_with_no_bindings_denied if {
	d := authz.decision with input as {
		"actor": {"roles": []},
		"action": "host.read",
		"resource": {"type": "host", "id": "abc"},
	}
	d == {"allow": false, "reason": "no_matching_rule"}
}
