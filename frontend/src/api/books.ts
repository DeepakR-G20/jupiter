import apiClient from './client';
import type { Book } from '../types';

export async function getBooks(): Promise<Book[]> {
  const { data } = await apiClient.get<{ books: Book[] }>('/books');
  return data.books ?? [];
}

export async function getBook(bookId: string): Promise<Book> {
  const { data } = await apiClient.get<Book>(`/books/${bookId}`);
  return data;
}
