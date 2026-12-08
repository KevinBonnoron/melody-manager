export type TaskType = 'download' | 'resync' | 'scan' | 'import' | 'artwork';
export type TaskStatus = 'pending' | 'running' | 'completed' | 'failed';

export interface Task {
  id: string;
  type: TaskType;
  name: string;
  status: TaskStatus;
  progress?: number;
  count?: number;
  skipped?: number;
  error?: string;
  createdAt: string;
  updatedAt: string;
}
