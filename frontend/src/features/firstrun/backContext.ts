/**
 * @file backContext.ts
 * @description The wizard hands its steps a way back to the step before (the Back button); the first step gets none. Kept apart from StepFrame so that file only exports components.
 * Used by: SetupWizard (provides it) and StepFrame (reads it).
 */
import { createContext } from 'react';

export const BackContext = createContext<(() => void) | null>(null);
