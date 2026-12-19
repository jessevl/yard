/**
 * @file people_.audit.tsx
 * @description The /people/audit route: the audit log.
 */
import { createFileRoute } from '@tanstack/react-router';
import { AuditPage } from '@/features/people/AuditPage';

export const Route = createFileRoute('/people_/audit')({
  component: AuditPage,
});
