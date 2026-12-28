/**
 * 用户管理演示数据（无 user.manage 权限时整页展示，均为虚构）
 */

import type { Admissions } from "@/queries/admissions";
import { UserRole, type UserListItem } from "@/types/auth";

export const MOCK_USERS: UserListItem[] = [
  { id: 1, name: "Demo Admin", username: "admin", displayName: "Demo Admin", email: "admin@example.com", role: UserRole.ADMIN, status: 1, createdAt: "2026-01-05T09:00:00Z", lastLoginAt: new Date(Date.now() - 4 * 60_000).toISOString(), kind: "local", lastActiveAdmin: true, passwordSet: true, canIssueSetupCode: false, canEndLogins: false },
  { id: 2, name: "Ops Lead", username: "ops-lead", displayName: "Ops Lead", email: "ops@example.com", role: UserRole.OPERATOR, status: 1, createdAt: "2026-02-11T10:30:00Z", lastLoginAt: new Date(Date.now() - 5 * 3600_000).toISOString(), kind: "local", lastActiveAdmin: false, passwordSet: true, lockedUntil: new Date(Date.now() + 25 * 60_000).toISOString(), canIssueSetupCode: true, canEndLogins: false },
  { id: 3, name: "SRE Viewer (google)", username: "", displayName: "SRE Viewer", email: "viewer@example.com", role: UserRole.VIEWER, status: 1, createdAt: "2026-03-20T08:15:00Z", lastLoginAt: new Date(Date.now() - 26 * 3600_000).toISOString(), kind: "social", upstream: "google", lastActiveAdmin: false, passwordSet: false, canIssueSetupCode: false, canEndLogins: true },
  { id: 4, name: "New Member (google)", username: "", displayName: "New Member", email: "member@example.com", role: UserRole.MEMBER, status: 1, createdAt: "2026-09-01T12:00:00Z", lastLoginAt: new Date(Date.now() - 3 * 86400_000).toISOString(), kind: "social", upstream: "google", lastActiveAdmin: false, passwordSet: false, canIssueSetupCode: false, canEndLogins: true },
  { id: 5, name: "Former Intern", username: "former-intern", displayName: "Former Intern", email: "intern@example.com", role: UserRole.VIEWER, status: 0, createdAt: "2026-04-02T07:45:00Z", kind: "local", lastActiveAdmin: false, passwordSet: true, canIssueSetupCode: false, canEndLogins: false },
  { id: 6, name: "New Colleague", username: "new-colleague", displayName: "New Colleague", email: "", role: UserRole.VIEWER, status: 1, createdAt: new Date(Date.now() - 2 * 3600_000).toISOString(), kind: "local", lastActiveAdmin: false, passwordSet: false, canIssueSetupCode: true, canEndLogins: false },
];

const since = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

export const MOCK_ADMISSIONS: Admissions = {
  waiting: [
    { id: 11, name: "Robin Demo (google)", email: "robin@example.com", emailVerified: true, upstream: "google", appliedAt: since(50), lastAttemptAt: since(12) },
    { id: 12, name: "Admin (google)", email: "someone@example.net", emailVerified: false, upstream: "google", appliedAt: since(26 * 60), lastAttemptAt: since(26 * 60) },
  ],
  rejected: [{ id: 9, name: "Unknown Visitor (google)", email: "visitor@example.org", emailVerified: true, upstream: "google", appliedAt: since(9 * 24 * 60), lastAttemptAt: since(2 * 24 * 60) }],
  preapproved: [{ email: "new.teammate@example.com", role: 2, addedBy: "admin", addedAt: since(3 * 60) }],
  maxWaiting: 100,
  expiresInDays: 30,
  assignableRoles: [1, 2, 3],
  defaultRole: 1,
};
