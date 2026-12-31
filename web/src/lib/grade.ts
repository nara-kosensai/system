import type { components } from './api/schema';
import { v1 } from './auth';

/** 本人の今の年度の学年（10-FR-80） */
export type MyGrade = components['schemas']['MyGrade'];

export const GRADES = [1, 2, 3, 4, 5];
/** 模擬店の代表者になれる学年の下限（10-FR-43） */
export const SHOP_REPRESENTATIVE_GRADE = 3;

export const gradeApi = {
  get: () => v1<MyGrade>('/me/grade'),
  set: (grade: number) => v1<void>('/me/grade', 'PUT', { grade }),
};
