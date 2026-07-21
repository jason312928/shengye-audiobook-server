package database

// AssemblyJob is the narrow job projection required by the audio assembler.
type AssemblyJob struct {
	ID             string
	WorkDir        string
	OptionsJSON    string
	SourceFilename string
	Title          string
	Author         string
	Language       string
	CoverPath      string
}

type AssemblyChapter struct {
	ID       string
	Position int
	Title    string
}

type AssemblySegment struct {
	ID              string
	ChapterID       string
	ChapterPosition int
	GlobalPosition  int
	AudioPath       string
	PauseAfterMS    int
	Status          string
}

func (d *DB) GetAssemblyJob(id string) (AssemblyJob, error) {
	type row struct {
		WorkDir, OptionsJSON, SourceFilename string
		Title, Author, Language              string
		CoverPath                            *string
	}
	var value row
	result := d.Table("jobs").
		Select("work_dir, options_json, source_filename, title, author, language, cover_path").
		Where("id = ?", id).Take(&value)
	if result.Error != nil {
		if IsNotFound(result.Error) {
			return AssemblyJob{}, ErrNotFound
		}
		return AssemblyJob{}, result.Error
	}
	out := AssemblyJob{
		ID: id, WorkDir: value.WorkDir, OptionsJSON: value.OptionsJSON,
		SourceFilename: value.SourceFilename, Title: value.Title,
		Author: value.Author, Language: value.Language,
	}
	if value.CoverPath != nil {
		out.CoverPath = *value.CoverPath
	}
	return out, nil
}

func (d *DB) AssemblyChapters(jobID string) ([]AssemblyChapter, error) {
	var rows []AssemblyChapter
	if err := d.Table("chapters").Select("id, position, title").
		Where("job_id = ?", jobID).Order("position").Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (d *DB) AssemblySegments(jobID string) ([]AssemblySegment, error) {
	type row struct {
		ID, ChapterID, Status string
		GlobalPosition        int
		AudioPath             *string
		PauseAfterMS          int
		ChapterPosition       int
	}
	var rows []row
	if err := d.Table("segments s").
		Select("s.id, s.chapter_id, s.global_position, s.audio_path, s.pause_after_ms, s.status, c.position AS chapter_position").
		Joins("JOIN chapters c ON c.id = s.chapter_id").
		Where("s.job_id = ?", jobID).Order("s.global_position").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]AssemblySegment, 0, len(rows))
	for _, value := range rows {
		item := AssemblySegment{
			ID: value.ID, ChapterID: value.ChapterID,
			ChapterPosition: value.ChapterPosition, GlobalPosition: value.GlobalPosition,
			PauseAfterMS: value.PauseAfterMS, Status: value.Status,
		}
		if value.AudioPath != nil {
			item.AudioPath = *value.AudioPath
		}
		out = append(out, item)
	}
	return out, nil
}
