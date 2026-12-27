import { describe, expect, it } from 'vitest';
import { canonicalCity, citySuggestions } from './city-suggest';

const all = ['Rajkot', 'Surat', 'New Delhi', 'Ahmedabad', 'Navsari', 'Jamnagar'];

describe('citySuggestions', () => {
  it('offers cities starting with the typed letters first, then those containing them', () => {
    expect(citySuggestions(all, 'na')).toEqual(['Navsari', 'Jamnagar']);
    expect(citySuggestions(all, 'SU')).toEqual(['Surat']);
  });
  it('offers the most used cities for an empty field, at most a handful', () => {
    expect(citySuggestions(all, '', 3)).toEqual(['Rajkot', 'Surat', 'New Delhi']);
  });
  it('offers nothing once the typed city is a saved one', () => {
    expect(citySuggestions(all, ' surat ')).toEqual([]);
  });
  it('offers nothing for a city nobody typed before', () => {
    expect(citySuggestions(all, 'Mumbai')).toEqual([]);
  });
});

describe('canonicalCity', () => {
  it('saves a known city the way it is spelled most often', () => {
    expect(canonicalCity(all, 'surat')).toBe('Surat');
    expect(canonicalCity(all, ' new   delhi ')).toBe('New Delhi');
  });
  it('keeps a new city as typed, with its spaces tidied', () => {
    expect(canonicalCity(all, '  Vapi  ')).toBe('Vapi');
  });
});
