/**
 * @file roleText.ts
 * @description How a container's role reads in "What Yard found": "Web app · port 9000", "PostgreSQL", "Worker".
 * Used by: the "What Yard found" panel.
 */
import type { AnalysisService } from '@/api';

const DATABASES: Record<string, string> = { postgres: 'PostgreSQL', mariadb: 'MariaDB', mysql: 'MySQL', mongo: 'MongoDB', redis: 'Redis', valkey: 'Valkey' };

export function roleText(service: AnalysisService, webPort?: number): string {
  if (service.role === 'web') return webPort ? `Web app · port ${webPort}` : 'Web app';
  if (service.role === 'database') return DATABASES[service.database ?? ''] ?? (service.database ? service.database : 'Database');
  return 'Worker';
}
