export type UserMemoryEffort = 'high' | 'low' | 'medium';

export interface UserMemorySettings {
  effort?: UserMemoryEffort;
  enabled?: boolean;
  /**
   * Whether personality (MBTI + Big Five) extraction and injection are allowed for this user.
   * Absent or true = allowed; false = the user opted out.
   */
  personalityAnalysis?: boolean;
}
