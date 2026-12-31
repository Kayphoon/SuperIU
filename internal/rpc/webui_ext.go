package rpc

import "errors"

// GitStatus is the read-only working-tree summary that the WebUI shows for a
// project or one of its threads. Its JSON shape matches web/src/api/types.ts.
type GitStatus struct {
	Branch string     `json:"branch"`
	Ahead  int        `json:"ahead"`
	Behind int        `json:"behind"`
	Files  []DiffFile `json:"files"`
}

// DiffFile is one changed path relative to the checked-out directory.
type DiffFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Diff      string `json:"diff"`
}

// ReadFileResult is the preview payload for one project or worktree file.
type ReadFileResult struct {
	FilePath   string `json:"filePath"`
	Content    string `json:"content"`
	Truncated  bool   `json:"truncated"`
	Binary     bool   `json:"binary"`
	TotalLines int    `json:"totalLines"`
}

// ProjectFileEntry is one direct child returned by listProjectFiles.
type ProjectFileEntry struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size,omitempty"`
}

// ListProjectFilesResult is one directory listing for the WebUI file tree.
type ListProjectFilesResult struct {
	Files     []ProjectFileEntry `json:"files"`
	Truncated bool               `json:"truncated"`
}

// EditMemory edits one project memory note from the WebUI and returns the
// updated snapshot, exactly like the remember RPC. An empty id selects the
// unique text in oldText; oldText is still checked when id is set.
func (c *Client) EditMemory(project, id, oldText, newText string, rev int64) (Response, error) {
	resp, err := c.Call(Request{Op: "editMemory", Project: project, ID: id, Old: oldText, New: newText, Rev: rev})
	if err != nil {
		return Response{}, err
	}
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

// ProjectDiff reads the git status and working-tree diff for a project or a
// thread's worktree. A non-git directory yields an empty status, not an error.
func (c *Client) ProjectDiff(project, thread string) (GitStatus, error) {
	resp, err := c.Call(Request{Op: "projectDiff", Project: project, Thread: thread})
	if err != nil {
		return GitStatus{}, err
	}
	if resp.Error != "" {
		return GitStatus{}, errors.New(resp.Error)
	}
	if resp.GitStatus == nil {
		return GitStatus{Files: []DiffFile{}}, nil
	}
	out := *resp.GitStatus
	if out.Files == nil {
		out.Files = []DiffFile{}
	}
	return out, nil
}

// ReadFile reads a text preview of one file inside a project root or thread
// worktree. Binary files return an empty content with binary set; files larger
// than 256 KiB are truncated instead of failing.
func (c *Client) ReadFile(project, path, thread string) (ReadFileResult, error) {
	resp, err := c.Call(Request{Op: "readFile", Project: project, Path: path, Thread: thread})
	if err != nil {
		return ReadFileResult{}, err
	}
	if resp.Error != "" {
		return ReadFileResult{}, errors.New(resp.Error)
	}
	if resp.ReadFileResult == nil {
		return ReadFileResult{}, errors.New("invalid readFile response")
	}
	return *resp.ReadFileResult, nil
}

// WriteFileResult is the payload for overwriting one existing project file.
type WriteFileResult struct {
	FilePath     string `json:"filePath"`
	BytesWritten int    `json:"bytesWritten"`
	Saved        bool   `json:"saved"`
}

// SearchResult is one message matched by searchMessages.
type SearchResult struct {
	ProjectID   string `json:"projectId"`
	ThreadID    string `json:"threadId"`
	ThreadTitle string `json:"threadTitle"`
	MessageID   string `json:"messageId"`
	Snippet     string `json:"snippet"`
	Role        string `json:"role"`
	CreatedAt   string `json:"createdAt"`
}

// SearchMessagesResult is promoted to the top level for searchMessages.
type SearchMessagesResult struct {
	Results []SearchResult `json:"results"`
}

// WriteFile overwrites an existing text file inside a project root or thread
// worktree. It never creates new files and never writes inside .git.
func (c *Client) WriteFile(project, path, content, thread string) (WriteFileResult, error) {
	resp, err := c.Call(Request{Op: "writeFile", Project: project, Path: path, Content: content, Thread: thread})
	if err != nil {
		return WriteFileResult{}, err
	}
	if resp.Error != "" {
		return WriteFileResult{}, errors.New(resp.Error)
	}
	if resp.WriteFileResult == nil {
		return WriteFileResult{}, errors.New("invalid writeFile response")
	}
	return *resp.WriteFileResult, nil
}

// SearchMessages finds recent messages containing query, optionally limited to
// one project and/or thread. Limit defaults to 50 and is capped at 200.
func (c *Client) SearchMessages(query, project, thread string, limit int) ([]SearchResult, error) {
	resp, err := c.Call(Request{Op: "searchMessages", Query: query, Project: project, Thread: thread, Limit: limit})
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, errors.New(resp.Error)
	}
	if resp.SearchMessagesResult == nil {
		return []SearchResult{}, nil
	}
	out := resp.SearchMessagesResult.Results
	if out == nil {
		out = []SearchResult{}
	}
	return out, nil
}

// ListProjectFiles lists the direct children of one directory inside a
// project root or thread worktree. maxEntries <= 0 uses the default 500.
func (c *Client) ListProjectFiles(project, path, thread string, maxEntries int) (ListProjectFilesResult, error) {
	resp, err := c.Call(Request{Op: "listProjectFiles", Project: project, Path: path, Thread: thread, MaxEntries: maxEntries})
	if err != nil {
		return ListProjectFilesResult{}, err
	}
	if resp.Error != "" {
		return ListProjectFilesResult{}, errors.New(resp.Error)
	}
	if resp.ListProjectFilesResult == nil {
		return ListProjectFilesResult{}, errors.New("invalid listProjectFiles response")
	}
	out := *resp.ListProjectFilesResult
	if out.Files == nil {
		out.Files = []ProjectFileEntry{}
	}
	return out, nil
}
