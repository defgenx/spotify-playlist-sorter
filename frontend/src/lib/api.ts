import type {
  AuthResponse,
  ExecutionResult,
  PlanOptions,
  PlaylistAssessment,
  PlaylistsResponse,
  SortPlan,
  User,
} from './types';

const API_BASE = '/api';

class ApiClient {
  private async fetch<T>(endpoint: string, options?: RequestInit): Promise<T> {
    const response = await fetch(`${API_BASE}${endpoint}`, {
      ...options,
      credentials: 'include',
      headers: {
        'Content-Type': 'application/json',
        ...options?.headers,
      },
    });

    if (!response.ok) {
      const text = await response.text();
      let message = text || `HTTP ${response.status}`;
      try {
        message = JSON.parse(text).error ?? message;
      } catch {
        // Not JSON: keep the raw text.
      }
      throw new Error(message);
    }

    return response.json();
  }

  // Auth
  async getLoginUrl(): Promise<AuthResponse> {
    return this.fetch<AuthResponse>('/auth/login');
  }

  async completeLogin(token: string): Promise<void> {
    await this.fetch(`/auth/complete?token=${encodeURIComponent(token)}`);
  }

  async getCurrentUser(): Promise<User> {
    return this.fetch<User>('/auth/me');
  }

  async logout(): Promise<void> {
    await this.fetch('/auth/logout', { method: 'POST' });
  }

  // Playlists
  async listPlaylists(refresh = false): Promise<PlaylistsResponse> {
    return this.fetch<PlaylistsResponse>(`/playlists${refresh ? '?refresh=true' : ''}`);
  }

  async assessPlaylists(playlistIds: string[]): Promise<PlaylistAssessment[]> {
    const res = await this.fetch<{ assessments: PlaylistAssessment[] }>('/playlists/assess', {
      method: 'POST',
      body: JSON.stringify({ playlistIds }),
    });
    return res.assessments;
  }

  // Sort
  async createSortPlan(options: PlanOptions): Promise<SortPlan> {
    return this.fetch<SortPlan>('/sort/plan', {
      method: 'POST',
      body: JSON.stringify(options),
    });
  }

  async executeSortPlan(planId: string, dryRun: boolean): Promise<ExecutionResult> {
    return this.fetch<ExecutionResult>('/sort/execute', {
      method: 'POST',
      body: JSON.stringify({ planId, dryRun }),
    });
  }
}

export const api = new ApiClient();
