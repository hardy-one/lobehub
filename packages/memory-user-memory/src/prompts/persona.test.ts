import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import { describe, expect, it } from 'vitest';

import { userPersonaPrompt } from './persona';

describe('userPersonaPrompt', () => {
  it('drops task and event tracking items from coverage and structure', () => {
    expect(userPersonaPrompt).not.toContain('Current focus areas');
    expect(userPersonaPrompt).not.toContain('Recent events and milestones');
    expect(userPersonaPrompt).not.toContain('Risks, blockers');
    expect(userPersonaPrompt).not.toContain('Current focus');
    expect(userPersonaPrompt).not.toContain('Recent highlights');
    expect(userPersonaPrompt).not.toContain('Goals and risks');
  });

  it('forbids task-level details from entering the persona', () => {
    expect(userPersonaPrompt).toContain('durable profile');
    expect(userPersonaPrompt).toContain('not a task log, changelog, or project ledger');
    expect(userPersonaPrompt).toContain('tickets');
    expect(userPersonaPrompt).toContain('PRs');
    expect(userPersonaPrompt).toContain('branch names or their progress and status');
    expect(userPersonaPrompt).toContain(
      'project names, program or initiative names, grant or approval numbers',
    );
    expect(userPersonaPrompt).toContain('document titles, section numbers, or template file names');
    expect(userPersonaPrompt).toContain('one-off troubleshooting details or temporary timelines');
  });

  it('asks to strip task details when merging the existing persona baseline', () => {
    expect(userPersonaPrompt).toContain('actively strip or generalize');
    expect(userPersonaPrompt).toContain('never keep those details as-is');
    expect(userPersonaPrompt).toContain(
      'Only the user-provided notes may ask to keep a specific wording',
    );
  });

  it('treats recent events as evidence for durable traits only', () => {
    expect(userPersonaPrompt).toContain('Recent events are evidence of enduring traits only');
    expect(userPersonaPrompt).toContain('never copy the events, dates, or task details themselves');
  });

  it('lets explicit user notes override the exclusion rules', () => {
    expect(userPersonaPrompt).toContain('User-provided notes are explicit instructions');
    expect(userPersonaPrompt).toContain('follow them over the exclusion rules');
  });

  it('keeps the length ceiling, output fields, and template placeholders', () => {
    expect(userPersonaPrompt).toContain('3000 as a hard ceiling');

    for (const field of [
      '"persona"',
      '"tagline"',
      '"diff"',
      '"memoryIds"',
      '"reasoning"',
      '"sourceIds"',
    ]) {
      expect(userPersonaPrompt).toContain(field);
    }

    const rendered = renderPlaceholderTemplate(userPersonaPrompt, {
      language: 'English',
      topK: 10,
      username: 'User',
    });

    expect(rendered).toContain('how you understand User');
    expect(rendered).toContain('Always write in English');
    expect(rendered).not.toContain('{{ username }}');
    expect(rendered).not.toContain('{{ language }}');
  });
});
