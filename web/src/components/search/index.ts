export { SearchView } from './SearchView';
export type { SearchViewProps } from './SearchView';
export {
  searchMessagesLocal,
  findHighlightRanges,
  extractSearchableParts,
  buildCombinedSearchText,
  buildSnippet,
  getMessageText,
} from './searchIndex';
export type {
  HighlightRange,
  SearchablePart,
  CombinedSearchText,
  SnippetResult,
  SearchMessagesLocalOptions,
  LocalSearchHit,
} from './searchIndex';
