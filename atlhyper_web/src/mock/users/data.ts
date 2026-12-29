/**
 * 成员名单的演示数据（无 user.manage 权限时整页展示，均为虚构）
 */

import { UserRole, type MemberListItem } from "@/types/auth";

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const HOUR = 60;
const DAY = 24 * HOUR;

export const MOCK_MEMBERS: MemberListItem[] = [
  { id: 1, name: "Demo Admin (google)", username: "", displayName: "Demo Admin", email: "admin@example.com", role: UserRole.ADMIN, status: 1, createdAt: ago(200 * DAY), registeredAt: ago(200 * DAY), lastLoginAt: ago(4), kind: "social", upstream: "google", lastActiveAdmin: false, actions: [] },
  { id: 2, name: "admin", username: "admin", displayName: "", email: "", role: UserRole.ADMIN, status: 1, createdAt: ago(210 * DAY), registeredAt: ago(210 * DAY), lastLoginAt: ago(30 * HOUR), kind: "local", lastActiveAdmin: false, actions: [] },
  { id: 3, name: "Ops Lead", username: "", displayName: "Ops Lead", email: "ops@example.com", role: UserRole.OPERATOR, status: 1, createdAt: ago(90 * DAY), addedBy: "Demo Admin", registeredAt: ago(89 * DAY), lastLoginAt: ago(5 * HOUR), kind: "local", lastActiveAdmin: false, lockedUntil: new Date(Date.now() + 25 * 60_000).toISOString(), actions: [] },
  { id: 4, name: "new.teammate@example.com", username: "", displayName: "", email: "new.teammate@example.com", role: UserRole.VIEWER, status: 1, createdAt: ago(2 * HOUR), addedBy: "Demo Admin", kind: "local", lastActiveAdmin: false, actions: [] },
  { id: 5, name: "Former Intern (google)", username: "", displayName: "Former Intern", email: "intern@example.com", role: UserRole.VIEWER, status: 0, createdAt: ago(60 * DAY), addedBy: "Ops Lead", registeredAt: ago(60 * DAY), lastLoginAt: ago(8 * DAY), kind: "social", upstream: "google", lastActiveAdmin: false, actions: [] },
];
