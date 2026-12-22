# Recipe format

Each recipe is one Markdown file in the `recipes` folder. The file name,
without `.md`, is the recipe's address: `marry-me-chicken.md` opens at
`?recipe=marry-me-chicken`. Names use letters, digits, dots, dashes, and
underscores. Grubmoire makes one from the title when you add a recipe in the
browser, and keeps it when you rename the recipe, so links don't break.

```markdown
---
title: "Weeknight Lasagna"
source_url: "https://example.com/lasagna"
image: "images/weeknight-lasagna.jpg"
tags: ["dinner", "pasta"]
servings: 6
working_time: 25
waiting_time: 45
rating: 4
---

# Weeknight Lasagna

A short description. Blank lines make new paragraphs.

## Ingredients

- 12 lasagna noodles
- 2 cups ricotta

### Sauce

- 1 jar marinara
- 1 lb Italian sausage

## Directions

1. Boil the noodles.
2. Brown the sausage,
   then stir in the marinara.

### To serve

1. Rest 10 minutes before slicing.

## Notes

Freezes well. Thaw overnight in the fridge.
```

## Frontmatter

All fields are optional.

| Field          | Meaning                                                                                           |
| -------------- | ------------------------------------------------------------------------------------------------- |
| `title`        | The recipe's name. Without it, the first `# Heading` is used, then the file name.                  |
| `source_url`   | Where the recipe came from. Shown as an **Original source** link.                                 |
| `image`        | A photo in the `images` folder (`images/name.jpg`) or a web address.                              |
| `tags`         | A list, like `["dinner", "quick"]`. `keywords` works too.                                          |
| `servings`     | A number or short text, like `4` or `6-8`.                                                        |
| `working_time` | Prep time in minutes. `prep_time` works too.                                                       |
| `waiting_time` | Cook time in minutes, including baking, resting, or rising. `cook_time` works too.                |
| `rating`       | `1` to `5` stars, or `6` for a "rare special" that glows gold in the lucky spinner. `null` is unrated. |

Other keys are kept when the recipe is saved from the browser, so you can add
your own.

## Body

- **Description:** the text between the `# Title` and the first `##` section.
- **`## Ingredients`:** one per line, as a `-` list. A `### Heading` starts a
  group, like "Sauce" or "Topping".
- **`## Directions`:** numbered steps, with `### Heading` groups. Indent a
  line to continue the step above it. `## Instructions`, `## Method`, and
  `## Steps` work too.
- **`## Notes`:** anything else: tips, swaps, what to change next time.
  `- ` lines become a list.
- **Other `##` sections**, like `## Wine pairing`, are shown after the notes
  and kept as written.

In descriptions, ingredients, steps, and notes, `**bold**`, `*italic*`, and
`[links](https://example.com)` are shown formatted.

## Editing by hand

Grubmoire reads the folder on every page load, so new, edited, and deleted files
show up without a restart. If someone saves a recipe in the browser after
you've changed its file, they're asked to reload first rather than overwriting
your change.

A file whose frontmatter isn't valid YAML is skipped, with a
`skipping recipes/...` line in the logs explaining why.
